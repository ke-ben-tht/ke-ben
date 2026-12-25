package com.keben.app.core.security

import android.content.Context
import android.os.Build
import android.os.UserManager
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import android.security.keystore.UserNotAuthenticatedException
import androidx.biometric.BiometricPrompt
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileNotFoundException
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.nio.file.AtomicMoveNotSupportedException
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.Paths
import java.nio.file.StandardCopyOption
import java.security.GeneralSecurityException
import java.security.KeyStore
import java.security.MessageDigest
import java.security.ProviderException
import java.security.SecureRandom
import java.util.Arrays
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import javax.crypto.AEADBadTagException
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.PBEKeySpec
import javax.crypto.spec.SecretKeySpec

class KeystoreCorruptionException(
    message: String,
    cause: Throwable? = null,
) : Exception(message, cause)

class KeystoreLockedException(
    message: String,
    cause: Throwable? = null,
) : Exception(message, cause)

interface SecureKeyValueStore {
    fun loadItem(service: String, account: String): ByteArray?
    fun saveItem(data: ByteArray, service: String, account: String)
    fun deleteItem(service: String, account: String)
}

data class StreamSealResult(
    val sha256Hex: String,
    val byteCount: Long,
)

class AndroidKeystoreKeyValueStore(context: Context) : SecureKeyValueStore {
    internal val appContext: Context = context.applicationContext ?: context
    private val storeLock = Any()
    private val cachedKeys = ConcurrentHashMap<String, SecretKey>()

    @Volatile
    private var cachedCanonicalRootPath: String? = null

    @Volatile
    private var cachedCanonicalRootDir: File? = null

    @Volatile
    private var cachedCanonicalRootNioPath: Path? = null

    override fun loadItem(service: String, account: String): ByteArray? {
        synchronized(storeLock) {
            ensureCredentialStorageUnlocked()
            val targetFile = resolveItemFile(service, account)
            if (!targetFile.exists()) {
                return null
            }
            val encrypted = try {
                targetFile.readBytes()
            } catch (_: FileNotFoundException) {
                return null
            } catch (error: IOException) {
                throw KeystoreCorruptionException("Failed to read encrypted keystore entry", error)
            }
            if (encrypted.size < AesGcmCrypto.IV_SIZE_BYTES + AesGcmCrypto.TAG_SIZE_BYTES) {
                throw KeystoreCorruptionException("Encrypted keystore entry is truncated")
            }
            val alias = kekAliasFor(service)
            val associatedData = associatedDataFor(service, account)
            val cachedKey = cachedKeys[alias]
            if (cachedKey != null) {
                try {
                    return decryptWithKek(
                        combined = encrypted,
                        secretKey = cachedKey,
                        associatedData = associatedData,
                    )
                } catch (error: KeystoreLockedException) {
                    cachedKeys.remove(alias, cachedKey)
                    throw error
                } catch (_: KeystoreCorruptionException) {
                    cachedKeys.remove(alias, cachedKey)
                }
            }
            val freshKey = loadExistingKek(alias)
                ?: throw KeystoreCorruptionException("Keystore encryption key is missing for existing ciphertext")
            cachedKeys[alias] = freshKey
            return try {
                decryptWithKek(
                    combined = encrypted,
                    secretKey = freshKey,
                    associatedData = associatedData,
                )
            } catch (error: Exception) {
                cachedKeys.remove(alias, freshKey)
                throw error
            }
        }
    }

    override fun saveItem(data: ByteArray, service: String, account: String) {
        synchronized(storeLock) {
            ensureCredentialStorageUnlocked()
            val targetFile = resolveItemFile(service, account)
            val alias = kekAliasFor(service)
            val associatedData = associatedDataFor(service, account)
            val cachedKey = cachedKeys[alias]
            val encrypted = if (cachedKey != null) {
                try {
                    encryptWithKek(
                        plaintext = data,
                        secretKey = cachedKey,
                        associatedData = associatedData,
                    )
                } catch (error: KeystoreLockedException) {
                    cachedKeys.remove(alias, cachedKey)
                    throw error
                } catch (_: KeystoreCorruptionException) {
                    cachedKeys.remove(alias, cachedKey)
                    val freshKey = loadOrCreateKek(alias)
                    cachedKeys[alias] = freshKey
                    try {
                        encryptWithKek(
                            plaintext = data,
                            secretKey = freshKey,
                            associatedData = associatedData,
                        )
                    } catch (retryError: Exception) {
                        cachedKeys.remove(alias, freshKey)
                        throw retryError
                    }
                }
            } else {
                val freshKey = loadOrCreateKek(alias)
                cachedKeys[alias] = freshKey
                try {
                    encryptWithKek(
                        plaintext = data,
                        secretKey = freshKey,
                        associatedData = associatedData,
                    )
                } catch (error: Exception) {
                    cachedKeys.remove(alias, freshKey)
                    throw error
                }
            }
            writeAtomically(targetFile, encrypted)
        }
    }

    override fun deleteItem(service: String, account: String) {
        synchronized(storeLock) {
            ensureCredentialStorageUnlocked()
            val targetFile = resolveItemFile(service, account)
            if (!targetFile.exists()) {
                return
            }
            if (targetFile.delete() || !targetFile.exists()) {
                return
            }
            if (targetFile.delete() || !targetFile.exists()) {
                return
            }
            try {
                FileOutputStream(targetFile, false).use { output ->
                    output.flush()
                    output.fd.sync()
                }
            } catch (_: IOException) {
            }
            targetFile.delete()
            if (targetFile.exists() && targetFile.length() > 0L) {
                throw IOException("Failed to delete keystore entry")
            }
        }
    }

    fun purgeStaleStagingFiles(modifiedBeforeMillis: Long? = null) {
        synchronized(storeLock) {
            val rootDir = try {
                ensureCanonicalRoot().first
            } catch (_: Exception) {
                return
            }
            if (!rootDir.exists() || !rootDir.isDirectory) {
                return
            }
            sweepTmpFilesInDirectory(rootDir, modifiedBeforeMillis)
            val entries = rootDir.listFiles() ?: return
            for (entry in entries) {
                if (entry.isDirectory) {
                    sweepTmpFilesInDirectory(entry, modifiedBeforeMillis)
                }
            }
        }
    }

    private fun sweepTmpFilesInDirectory(
        directory: File,
        modifiedBeforeMillis: Long?,
    ) {
        val entries = directory.listFiles() ?: return
        for (entry in entries) {
            if (!entry.isFile || !entry.name.endsWith(STAGING_FILE_EXTENSION)) {
                continue
            }
            if (modifiedBeforeMillis != null && entry.lastModified() >= modifiedBeforeMillis) {
                continue
            }
            runCatching { entry.delete() }
        }
    }

    private fun ensureCanonicalRoot(): Pair<File, Path> {
        val existingDir = cachedCanonicalRootDir
        val existingPath = cachedCanonicalRootNioPath
        if (existingDir != null && existingPath != null && cachedCanonicalRootPath != null) {
            return existingDir to existingPath
        }
        val baseDir = try {
            appContext.noBackupFilesDir
        } catch (error: IllegalStateException) {
            throw KeystoreLockedException("Credential-encrypted storage is unavailable", error)
        } ?: throw KeystoreLockedException("Credential-encrypted storage is unavailable")
        val rootDir = File(baseDir, ROOT_DIRECTORY_NAME)
        val canonicalPath = rootDir.canonicalPath
        val canonicalDir = File(canonicalPath)
        val canonicalNioPath = Paths.get(canonicalPath)
        cachedCanonicalRootPath = canonicalPath
        cachedCanonicalRootDir = canonicalDir
        cachedCanonicalRootNioPath = canonicalNioPath
        return canonicalDir to canonicalNioPath
    }

    private fun ensureCredentialStorageUnlocked() {
        val userManager = appContext.getSystemService(UserManager::class.java)
        if (userManager != null && !userManager.isUserUnlocked) {
            throw KeystoreLockedException("Device credential storage is locked")
        }
    }

    private fun resolveItemFile(service: String, account: String): File {
        require(service.isNotBlank()) { "Keystore service must not be blank" }
        require(account.isNotBlank()) { "Keystore account must not be blank" }
        val (canonicalRootDir, canonicalRootNioPath) = ensureCanonicalRoot()
        val serviceDir = File(canonicalRootDir, sanitizeSegment(service))
        val targetFile = File(serviceDir, "${sanitizeSegment(account)}$ENCRYPTED_FILE_EXTENSION")
        val normalizedTarget = targetFile.toPath().normalize()
        if (!normalizedTarget.startsWith(canonicalRootNioPath) || normalizedTarget == canonicalRootNioPath) {
            throw IllegalArgumentException("Resolved keystore path escapes root directory")
        }
        return targetFile
    }

    private fun loadAndroidKeyStore(): KeyStore {
        return try {
            KeyStore.getInstance(ANDROID_KEYSTORE_PROVIDER).apply {
                load(null)
            }
        } catch (error: GeneralSecurityException) {
            throw KeystoreCorruptionException("Failed to initialize AndroidKeyStore", error)
        } catch (error: IOException) {
            throw KeystoreCorruptionException("Failed to load AndroidKeyStore", error)
        } catch (error: ProviderException) {
            throw mapProviderException("AndroidKeyStore provider failed", error)
        }
    }

    private fun loadExistingKek(alias: String): SecretKey? {
        val keyStore = loadAndroidKeyStore()
        return try {
            val entry = keyStore.getKey(alias, null) ?: return null
            entry as? SecretKey
                ?: throw KeystoreCorruptionException("Keystore entry is not a secret key")
        } catch (error: KeystoreCorruptionException) {
            throw error
        } catch (error: UserNotAuthenticatedException) {
            throw KeystoreLockedException("Keystore key requires user authentication", error)
        } catch (error: KeyPermanentlyInvalidatedException) {
            throw KeystoreCorruptionException("Keystore key was permanently invalidated", error)
        } catch (error: GeneralSecurityException) {
            throw KeystoreCorruptionException("Failed to retrieve Keystore key", error)
        } catch (error: ProviderException) {
            throw mapProviderException("AndroidKeyStore key retrieval failed", error)
        }
    }

    private fun loadOrCreateKek(alias: String): SecretKey {
        return loadExistingKek(alias) ?: generateKek(alias)
    }

    private fun generateKek(alias: String): SecretKey {
        return try {
            val keyGenerator = KeyGenerator.getInstance(
                KeyProperties.KEY_ALGORITHM_AES,
                ANDROID_KEYSTORE_PROVIDER,
            )
            val parameterSpec = KeyGenParameterSpec.Builder(
                alias,
                KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
            )
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(AesGcmCrypto.KEY_SIZE_BITS)
                .setRandomizedEncryptionRequired(true)
                .build()
            keyGenerator.init(parameterSpec)
            keyGenerator.generateKey()
        } catch (error: UserNotAuthenticatedException) {
            throw KeystoreLockedException("Keystore key generation requires authentication", error)
        } catch (error: GeneralSecurityException) {
            throw KeystoreCorruptionException("Failed to generate Keystore key", error)
        } catch (error: ProviderException) {
            throw mapProviderException("AndroidKeyStore key generation failed", error)
        }
    }

    private fun encryptWithKek(
        plaintext: ByteArray,
        secretKey: SecretKey,
        associatedData: ByteArray,
    ): ByteArray {
        return try {
            val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
            cipher.init(Cipher.ENCRYPT_MODE, secretKey)
            val iv = cipher.iv
            if (iv == null || iv.size != AesGcmCrypto.IV_SIZE_BYTES) {
                throw KeystoreCorruptionException("Unexpected GCM IV length from AndroidKeyStore")
            }
            cipher.updateAAD(associatedData)
            val ciphertextWithTag = cipher.doFinal(plaintext)
            val combined = ByteArray(iv.size + ciphertextWithTag.size)
            System.arraycopy(iv, 0, combined, 0, iv.size)
            System.arraycopy(ciphertextWithTag, 0, combined, iv.size, ciphertextWithTag.size)
            combined
        } catch (error: KeystoreCorruptionException) {
            throw error
        } catch (error: UserNotAuthenticatedException) {
            throw KeystoreLockedException("Keystore encryption requires authentication", error)
        } catch (error: KeyPermanentlyInvalidatedException) {
            throw KeystoreCorruptionException("Keystore key was permanently invalidated", error)
        } catch (error: GeneralSecurityException) {
            throw KeystoreCorruptionException("Failed to encrypt keystore entry", error)
        } catch (error: ProviderException) {
            throw mapProviderException("AndroidKeyStore encryption failed", error)
        }
    }

    private fun decryptWithKek(
        combined: ByteArray,
        secretKey: SecretKey,
        associatedData: ByteArray,
    ): ByteArray {
        return try {
            val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
            val parameterSpec = GCMParameterSpec(
                AesGcmCrypto.TAG_SIZE_BITS,
                combined,
                0,
                AesGcmCrypto.IV_SIZE_BYTES,
            )
            cipher.init(Cipher.DECRYPT_MODE, secretKey, parameterSpec)
            cipher.updateAAD(associatedData)
            cipher.doFinal(
                combined,
                AesGcmCrypto.IV_SIZE_BYTES,
                combined.size - AesGcmCrypto.IV_SIZE_BYTES,
            )
        } catch (error: UserNotAuthenticatedException) {
            throw KeystoreLockedException("Keystore decryption requires authentication", error)
        } catch (error: KeyPermanentlyInvalidatedException) {
            throw KeystoreCorruptionException("Keystore key was permanently invalidated", error)
        } catch (error: AEADBadTagException) {
            throw KeystoreCorruptionException("Keystore ciphertext authentication failed", error)
        } catch (error: GeneralSecurityException) {
            throw KeystoreCorruptionException("Failed to decrypt keystore entry", error)
        } catch (error: ProviderException) {
            throw mapProviderException("AndroidKeyStore decryption failed", error)
        }
    }

    private fun mapProviderException(message: String, error: ProviderException): Exception {
        var current: Throwable? = error.cause
        while (current != null) {
            if (current is UserNotAuthenticatedException) {
                return KeystoreLockedException(message, error)
            }
            current = current.cause
        }
        return KeystoreCorruptionException(message, error)
    }

    private fun writeAtomically(targetFile: File, encrypted: ByteArray) {
        val parentDir = targetFile.parentFile
            ?: throw IOException("Missing parent directory for keystore entry")
        if (!parentDir.exists() && !parentDir.mkdirs() && !parentDir.isDirectory) {
            throw IOException("Failed to create keystore directory")
        }
        val tempFile = File(parentDir, "${targetFile.name}.${UUID.randomUUID()}.tmp")
        var moved = false
        try {
            FileOutputStream(tempFile).use { output ->
                output.write(encrypted)
                output.flush()
                output.fd.sync()
            }
            moveAtomically(tempFile, targetFile)
            moved = true
        } finally {
            if (!moved && tempFile.exists()) {
                tempFile.delete()
            }
        }
    }

    private fun moveAtomically(source: File, destination: File) {
        try {
            Files.move(
                source.toPath(),
                destination.toPath(),
                StandardCopyOption.REPLACE_EXISTING,
                StandardCopyOption.ATOMIC_MOVE,
            )
        } catch (_: AtomicMoveNotSupportedException) {
            Files.move(
                source.toPath(),
                destination.toPath(),
                StandardCopyOption.REPLACE_EXISTING,
            )
        }
    }

    private fun kekAliasFor(service: String): String {
        return "$KEK_ALIAS_PREFIX${sanitizeSegment(service)}"
    }

    private fun associatedDataFor(service: String, account: String): ByteArray {
        return "${service.length}:$service:${account.length}:$account".toByteArray(Charsets.UTF_8)
    }

    private fun sanitizeSegment(raw: String): String {
        val trimmed = raw.trim()
        require(trimmed.isNotEmpty()) { "Keystore path segment must not be empty" }
        val mapped = buildString(trimmed.length) {
            for (character in trimmed) {
                val isSafeAscii = character in 'a'..'z' ||
                    character in 'A'..'Z' ||
                    character in '0'..'9' ||
                    character == '_' ||
                    character == '-'
                append(if (isSafeAscii) character else '_')
            }
        }
        val prefix = mapped.take(MAX_SEGMENT_PREFIX_LENGTH)
        if (prefix == raw && prefix.isNotEmpty()) {
            return prefix
        }
        val disambiguator = AesGcmCrypto.sha256Hex(raw.toByteArray(Charsets.UTF_8))
            .take(SEGMENT_HASH_SUFFIX_LENGTH)
        return "${prefix}_$disambiguator"
    }

    companion object {
        private const val ANDROID_KEYSTORE_PROVIDER = "AndroidKeyStore"
        private const val AES_GCM_TRANSFORMATION = "AES/GCM/NoPadding"
        private const val ROOT_DIRECTORY_NAME = "keben_keystore"
        private const val ENCRYPTED_FILE_EXTENSION = ".enc"
        private const val STAGING_FILE_EXTENSION = ".tmp"
        private const val KEK_ALIAS_PREFIX = "com.keben.keystore.kek."
        private const val MAX_SEGMENT_PREFIX_LENGTH = 64
        private const val SEGMENT_HASH_SUFFIX_LENGTH = 12
    }
}

object AesGcmCrypto {
    const val KEY_SIZE_BYTES = 32
    const val KEY_SIZE_BITS = 256
    const val IV_SIZE_BYTES = 12
    const val TAG_SIZE_BITS = 128
    const val TAG_SIZE_BYTES = 16
    const val STREAM_BUFFER_SIZE_BYTES = 262_144
    const val CHUNKED_AEAD_CHUNK_SIZE_BYTES = 65_536
    const val CHUNKED_AEAD_HEADER_SIZE_BYTES = 24

    private const val MIN_CHUNKED_AEAD_CHUNK_SIZE_BYTES = 1_024
    private const val MAX_CHUNKED_AEAD_CHUNK_SIZE_BYTES = 1_048_576
    private const val SINGLE_SHOT_V3_MAGIC_SIZE_BYTES = 8
    private const val SINGLE_SHOT_V3_HEADER_SIZE_BYTES = SINGLE_SHOT_V3_MAGIC_SIZE_BYTES + IV_SIZE_BYTES
    private const val CHUNKED_AEAD_AAD_SIZE_BYTES = CHUNKED_AEAD_HEADER_SIZE_BYTES + 8 + 1
    private const val MAX_CHUNK_INDEX: Long = 0xFFFFFFFFL
    private const val AES_ALGORITHM = "AES"
    private const val AES_GCM_TRANSFORMATION = "AES/GCM/NoPadding"
    private const val SHA_256_ALGORITHM = "SHA-256"

    private val chunkedAeadV2Magic = byteArrayOf(
        0x4B, 0x42, 0x4E, 0x56, 0x32, 0x47, 0x43, 0x4D,
    )
    private val chunkedAeadV3Magic = byteArrayOf(
        0x4B, 0x42, 0x4E, 0x56, 0x33, 0x47, 0x43, 0x4D,
    )
    private val singleShotV3Magic = byteArrayOf(
        0x4B, 0x42, 0x4E, 0x56, 0x33, 0x53, 0x47, 0x4C,
    )
    private val secureRandom = SecureRandom()
    private val hexDigits = charArrayOf(
        '0', '1', '2', '3', '4', '5', '6', '7',
        '8', '9', 'a', 'b', 'c', 'd', 'e', 'f',
    )

    fun isV3Payload(bytes: ByteArray): Boolean {
        return bytes.size >= SINGLE_SHOT_V3_MAGIC_SIZE_BYTES &&
            (hasChunkedV3Magic(bytes) || hasSingleShotV3Magic(bytes))
    }

    fun isV3File(file: File): Boolean {
        if (!file.isFile || file.length() < SINGLE_SHOT_V3_MAGIC_SIZE_BYTES.toLong()) {
            return false
        }
        val prefix = ByteArray(SINGLE_SHOT_V3_MAGIC_SIZE_BYTES)
        return try {
            FileInputStream(file).use { input ->
                var offset = 0
                while (offset < prefix.size) {
                    val read = input.read(prefix, offset, prefix.size - offset)
                    if (read < 0) {
                        return false
                    }
                    offset += read
                }
            }
            hasChunkedV3Magic(prefix) || hasSingleShotV3Magic(prefix)
        } catch (_: Exception) {
            false
        } finally {
            Arrays.fill(prefix, 0.toByte())
        }
    }

    fun generateRandomKey(): ByteArray {
        return generateRandomBytes(KEY_SIZE_BYTES)
    }

    fun generateRandomBytes(size: Int): ByteArray {
        require(size >= 0) { "Random byte count must be non-negative" }
        if (size == 0) {
            return ByteArray(0)
        }
        val buffer = ByteArray(size)
        secureRandom.nextBytes(buffer)
        return buffer
    }

    fun seal(
        plaintext: ByteArray,
        key: ByteArray,
        associatedData: ByteArray = ByteArray(0),
    ): ByteArray {
        require(key.size == KEY_SIZE_BYTES) { "AES-256 key must be 32 bytes" }
        val iv = generateRandomBytes(IV_SIZE_BYTES)
        val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
        val secretKey = SecretKeySpec(key, AES_ALGORITHM)
        cipher.init(Cipher.ENCRYPT_MODE, secretKey, GCMParameterSpec(TAG_SIZE_BITS, iv))
        val prefixBytes = if (associatedData.isNotEmpty()) {
            cipher.updateAAD(singleShotV3Magic)
            cipher.updateAAD(associatedData)
            SINGLE_SHOT_V3_HEADER_SIZE_BYTES
        } else {
            IV_SIZE_BYTES
        }
        val expectedOutputSize = maxOf(
            cipher.getOutputSize(plaintext.size),
            plaintext.size + TAG_SIZE_BYTES,
        )
        val combined = ByteArray(prefixBytes + expectedOutputSize)
        if (associatedData.isNotEmpty()) {
            System.arraycopy(singleShotV3Magic, 0, combined, 0, SINGLE_SHOT_V3_MAGIC_SIZE_BYTES)
            System.arraycopy(iv, 0, combined, SINGLE_SHOT_V3_MAGIC_SIZE_BYTES, IV_SIZE_BYTES)
        } else {
            System.arraycopy(iv, 0, combined, 0, IV_SIZE_BYTES)
        }
        val written = cipher.doFinal(plaintext, 0, plaintext.size, combined, prefixBytes)
        val totalSize = prefixBytes + written
        return if (totalSize == combined.size) combined else combined.copyOf(totalSize)
    }

    fun open(
        combined: ByteArray,
        key: ByteArray,
        associatedData: ByteArray = ByteArray(0),
        allowLegacyUnboundAad: Boolean = true,
    ): ByteArray {
        require(key.size == KEY_SIZE_BYTES) { "AES-256 key must be 32 bytes" }
        if (combined.size < IV_SIZE_BYTES + TAG_SIZE_BYTES) {
            throw KeystoreCorruptionException("Encrypted payload is truncated")
        }
        if (combined.size >= CHUNKED_AEAD_HEADER_SIZE_BYTES && hasChunkedV3Magic(combined)) {
            if (associatedData.isEmpty()) {
                throw KeystoreCorruptionException("Missing required associated data for v3 payload")
            }
            return openChunked(combined = combined, key = key, associatedData = associatedData)
        }
        if (combined.size >= SINGLE_SHOT_V3_HEADER_SIZE_BYTES + TAG_SIZE_BYTES && hasSingleShotV3Magic(combined)) {
            if (associatedData.isEmpty()) {
                throw KeystoreCorruptionException("Missing required associated data for v3 payload")
            }
            return try {
                val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
                val secretKey = SecretKeySpec(key, AES_ALGORITHM)
                val parameterSpec = GCMParameterSpec(
                    TAG_SIZE_BITS,
                    combined,
                    SINGLE_SHOT_V3_MAGIC_SIZE_BYTES,
                    IV_SIZE_BYTES,
                )
                cipher.init(Cipher.DECRYPT_MODE, secretKey, parameterSpec)
                cipher.updateAAD(singleShotV3Magic)
                cipher.updateAAD(associatedData)
                cipher.doFinal(
                    combined,
                    SINGLE_SHOT_V3_HEADER_SIZE_BYTES,
                    combined.size - SINGLE_SHOT_V3_HEADER_SIZE_BYTES,
                )
            } catch (error: GeneralSecurityException) {
                throw KeystoreCorruptionException("Failed to decrypt AES-GCM payload", error)
            }
        }
        if (combined.size >= CHUNKED_AEAD_HEADER_SIZE_BYTES && hasChunkedV2Magic(combined)) {
            if (!allowLegacyUnboundAad && associatedData.isNotEmpty()) {
                throw KeystoreCorruptionException("Legacy payload missing required associated data")
            }
            return openChunked(combined = combined, key = key, associatedData = ByteArray(0))
        }
        if (!allowLegacyUnboundAad && associatedData.isNotEmpty()) {
            throw KeystoreCorruptionException("Legacy payload missing required associated data")
        }
        return try {
            val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
            val secretKey = SecretKeySpec(key, AES_ALGORITHM)
            val parameterSpec = GCMParameterSpec(TAG_SIZE_BITS, combined, 0, IV_SIZE_BYTES)
            cipher.init(Cipher.DECRYPT_MODE, secretKey, parameterSpec)
            cipher.doFinal(combined, IV_SIZE_BYTES, combined.size - IV_SIZE_BYTES)
        } catch (error: GeneralSecurityException) {
            throw KeystoreCorruptionException("Failed to decrypt AES-GCM payload", error)
        }
    }

    fun sealToFile(
        input: InputStream,
        key: ByteArray,
        destination: File,
        syncToDisk: Boolean = true,
        chunkSizeBytes: Int = CHUNKED_AEAD_CHUNK_SIZE_BYTES,
        associatedData: ByteArray = ByteArray(0),
        checkCancellation: () -> Unit = {},
    ): StreamSealResult {
        require(key.size == KEY_SIZE_BYTES) { "AES-256 key must be 32 bytes" }
        require(chunkSizeBytes in MIN_CHUNKED_AEAD_CHUNK_SIZE_BYTES..MAX_CHUNKED_AEAD_CHUNK_SIZE_BYTES) {
            "Chunk size out of supported range"
        }
        val parentDir = destination.parentFile
            ?: throw IOException("Missing parent directory for encrypted file")
        if (!parentDir.exists() && !parentDir.mkdirs() && !parentDir.isDirectory) {
            throw IOException("Failed to create parent directory for encrypted file")
        }
        val stagingFile = File(parentDir, "${destination.name}.${UUID.randomUUID()}.tmp")
        val baseNonce = generateRandomBytes(IV_SIZE_BYTES)
        val useV3 = associatedData.isNotEmpty()
        val header = buildChunkedHeader(
            magic = if (useV3) chunkedAeadV3Magic else chunkedAeadV2Magic,
            chunkSizeBytes = chunkSizeBytes,
            baseNonce = baseNonce,
        )
        val chunkNonce = ByteArray(IV_SIZE_BYTES)
        val chunkAad = ByteArray(CHUNKED_AEAD_AAD_SIZE_BYTES + if (useV3) associatedData.size else 0)
        val secretKey = SecretKeySpec(key, AES_ALGORITHM)
        val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
        val digest = MessageDigest.getInstance(SHA_256_ALGORITHM)
        val inputBuffer = ByteArray(chunkSizeBytes)
        val outputBuffer = ByteArray(chunkSizeBytes + TAG_SIZE_BYTES + 64)
        var totalBytes = 0L
        var moved = false
        try {
            FileOutputStream(stagingFile).use { output ->
                output.write(header)
                var pendingByte = input.read()
                var chunkIndex = 0L
                while (true) {
                    checkCancellation()
                    if (chunkIndex > MAX_CHUNK_INDEX) {
                        throw IOException("Encrypted stream exceeds maximum supported chunk count")
                    }
                    var filled = 0
                    if (pendingByte >= 0) {
                        inputBuffer[0] = pendingByte.toByte()
                        filled = 1
                        pendingByte = -1
                    }
                    while (filled < chunkSizeBytes) {
                        val bytesRead = input.read(inputBuffer, filled, chunkSizeBytes - filled)
                        if (bytesRead < 0) {
                            break
                        }
                        if (bytesRead > 0) {
                            filled += bytesRead
                        }
                    }
                    if (filled == chunkSizeBytes) {
                        pendingByte = input.read()
                    }
                    val isFinal = pendingByte < 0
                    if (filled > 0) {
                        totalBytes += filled.toLong()
                        digest.update(inputBuffer, 0, filled)
                    }
                    deriveChunkNonce(baseNonce, chunkIndex, chunkNonce)
                    populateChunkAad(
                        header = header,
                        chunkIndex = chunkIndex,
                        isFinal = isFinal,
                        associatedData = if (useV3) associatedData else ByteArray(0),
                        destination = chunkAad,
                    )
                    cipher.init(Cipher.ENCRYPT_MODE, secretKey, GCMParameterSpec(TAG_SIZE_BITS, chunkNonce))
                    cipher.updateAAD(chunkAad)
                    val needed = cipher.getOutputSize(filled)
                    if (needed <= outputBuffer.size) {
                        val produced = cipher.doFinal(inputBuffer, 0, filled, outputBuffer, 0)
                        if (produced > 0) {
                            output.write(outputBuffer, 0, produced)
                        }
                    } else {
                        val sealedChunk = cipher.doFinal(inputBuffer, 0, filled)
                        if (sealedChunk.isNotEmpty()) {
                            output.write(sealedChunk)
                        }
                    }
                    if (isFinal) {
                        break
                    }
                    chunkIndex += 1L
                }
                output.flush()
                if (syncToDisk) {
                    output.fd.sync()
                }
            }
            moveFileAtomically(stagingFile, destination)
            moved = true
            return StreamSealResult(
                sha256Hex = toHexString(digest.digest()),
                byteCount = totalBytes,
            )
        } finally {
            Arrays.fill(baseNonce, 0.toByte())
            Arrays.fill(header, 0.toByte())
            Arrays.fill(chunkNonce, 0.toByte())
            Arrays.fill(chunkAad, 0.toByte())
            Arrays.fill(inputBuffer, 0.toByte())
            Arrays.fill(outputBuffer, 0.toByte())
            if (!moved && stagingFile.exists()) {
                stagingFile.delete()
            }
        }
    }

    private fun estimatePlaintextByteSizeFromHeader(
        prefixHeader: ByteArray,
        fileLength: Long,
    ): Long? {
        if (prefixHeader.size < CHUNKED_AEAD_HEADER_SIZE_BYTES) {
            return null
        }
        return if (hasChunkedV3Magic(prefixHeader) || hasChunkedV2Magic(prefixHeader)) {
            val chunkSize = readBigEndianInt(prefixHeader, 8)
            if (chunkSize !in MIN_CHUNKED_AEAD_CHUNK_SIZE_BYTES..MAX_CHUNKED_AEAD_CHUNK_SIZE_BYTES) {
                return null
            }
            val payloadBytes = fileLength - CHUNKED_AEAD_HEADER_SIZE_BYTES.toLong()
            if (payloadBytes < TAG_SIZE_BYTES.toLong()) {
                return null
            }
            val encryptedChunkMaxSize = chunkSize.toLong() + TAG_SIZE_BYTES.toLong()
            val chunkCount = (payloadBytes + encryptedChunkMaxSize - 1L) / encryptedChunkMaxSize
            if (chunkCount <= 0L || chunkCount > MAX_CHUNK_INDEX + 1L) {
                return null
            }
            val lastChunkEncryptedSize = payloadBytes - (chunkCount - 1L) * encryptedChunkMaxSize
            if (lastChunkEncryptedSize < TAG_SIZE_BYTES.toLong()) {
                return null
            }
            val overheadBytes = chunkCount * TAG_SIZE_BYTES.toLong()
            if (overheadBytes > payloadBytes) {
                return null
            }
            payloadBytes - overheadBytes
        } else if (hasSingleShotV3Magic(prefixHeader)) {
            val overhead = (SINGLE_SHOT_V3_HEADER_SIZE_BYTES + TAG_SIZE_BYTES).toLong()
            if (fileLength < overhead) {
                null
            } else {
                fileLength - overhead
            }
        } else {
            (fileLength - (IV_SIZE_BYTES + TAG_SIZE_BYTES).toLong()).coerceAtLeast(0L)
        }
    }

    fun estimatePlaintextByteSize(source: File): Long? {
        if (!source.isFile) {
            return null
        }
        val fileLength = source.length()
        if (fileLength < (IV_SIZE_BYTES + TAG_SIZE_BYTES).toLong()) {
            return null
        }
        val prefixHeader = ByteArray(CHUNKED_AEAD_HEADER_SIZE_BYTES)
        return try {
            FileInputStream(source).use { input ->
                var offset = 0
                while (offset < prefixHeader.size) {
                    val read = input.read(prefixHeader, offset, prefixHeader.size - offset)
                    if (read < 0) {
                        break
                    }
                    offset += read
                }
                if (offset < prefixHeader.size) {
                    return null
                }
            }
            estimatePlaintextByteSizeFromHeader(prefixHeader, fileLength)
        } catch (_: Exception) {
            null
        } finally {
            Arrays.fill(prefixHeader, 0.toByte())
        }
    }

    fun openFileToBytes(
        source: File,
        key: ByteArray,
        associatedData: ByteArray = ByteArray(0),
        allowLegacyUnboundAad: Boolean = true,
        checkCancellation: () -> Unit = {},
    ): ByteArray {
        require(key.size == KEY_SIZE_BYTES) { "AES-256 key must be 32 bytes" }
        if (!source.exists()) {
            throw FileNotFoundException("Encrypted source file not found")
        }
        val fileLength = source.length()
        if (fileLength < (IV_SIZE_BYTES + TAG_SIZE_BYTES).toLong()) {
            throw KeystoreCorruptionException("Encrypted payload is truncated")
        }
        val prefixHeader = ByteArray(CHUNKED_AEAD_HEADER_SIZE_BYTES)
        var output: ZeroableByteArrayOutputStream? = null
        try {
            FileInputStream(source).use { input ->
                readFullyOrThrowCorrupted(input, prefixHeader, CHUNKED_AEAD_HEADER_SIZE_BYTES)
                val estimatedSize = (estimatePlaintextByteSizeFromHeader(prefixHeader, fileLength) ?: fileLength)
                    .coerceIn(0L, Int.MAX_VALUE.toLong())
                    .toInt()
                val stream = ZeroableByteArrayOutputStream(
                    initialCapacity = estimatedSize.coerceAtLeast(64),
                )
                output = stream
                val secretKey = SecretKeySpec(key, AES_ALGORITHM)
                when {
                    hasChunkedV3Magic(prefixHeader) -> {
                        if (associatedData.isEmpty()) {
                            throw KeystoreCorruptionException("Missing required associated data for v3 payload")
                        }
                        openChunkedStreamToOutput(
                            header = prefixHeader,
                            input = input,
                            secretKey = secretKey,
                            output = stream,
                            associatedData = associatedData,
                            digest = null,
                            checkCancellation = checkCancellation,
                        )
                    }
                    hasChunkedV2Magic(prefixHeader) -> {
                        if (!allowLegacyUnboundAad && associatedData.isNotEmpty()) {
                            throw KeystoreCorruptionException("Legacy payload missing required associated data")
                        }
                        openChunkedStreamToOutput(
                            header = prefixHeader,
                            input = input,
                            secretKey = secretKey,
                            output = stream,
                            associatedData = ByteArray(0),
                            digest = null,
                            checkCancellation = checkCancellation,
                        )
                    }
                    hasSingleShotV3Magic(prefixHeader) -> {
                        if (associatedData.isEmpty()) {
                            throw KeystoreCorruptionException("Missing required associated data for v3 payload")
                        }
                        openSingleShotV3StreamToOutput(
                            prefixBytes = prefixHeader,
                            input = input,
                            secretKey = secretKey,
                            output = stream,
                            associatedData = associatedData,
                            digest = null,
                            checkCancellation = checkCancellation,
                        )
                    }
                    else -> {
                        if (!allowLegacyUnboundAad && associatedData.isNotEmpty()) {
                            throw KeystoreCorruptionException("Legacy payload missing required associated data")
                        }
                        openLegacyV1StreamToOutput(
                            prefixBytes = prefixHeader,
                            input = input,
                            secretKey = secretKey,
                            output = stream,
                            digest = null,
                            checkCancellation = checkCancellation,
                        )
                    }
                }
            }
            return checkNotNull(output).toByteArrayAndRelease()
        } catch (error: KeystoreCorruptionException) {
            throw error
        } catch (error: AEADBadTagException) {
            throw KeystoreCorruptionException("Failed to decrypt AES-GCM payload", error)
        } catch (error: GeneralSecurityException) {
            throw KeystoreCorruptionException("Failed to decrypt AES-GCM payload", error)
        } finally {
            Arrays.fill(prefixHeader, 0.toByte())
            output?.close()
        }
    }

    fun openToFile(
        source: File,
        key: ByteArray,
        destination: File,
        syncToDisk: Boolean = false,
        associatedData: ByteArray = ByteArray(0),
        allowLegacyUnboundAad: Boolean = true,
        expectedSha256Hex: String? = null,
        onStagingFileCreated: ((File) -> Unit)? = null,
        onStagingFileFinished: ((File) -> Unit)? = null,
        checkCancellation: () -> Unit = {},
    ) {
        require(key.size == KEY_SIZE_BYTES) { "AES-256 key must be 32 bytes" }
        if (!source.exists()) {
            throw FileNotFoundException("Encrypted source file not found")
        }
        if (source.length() < (IV_SIZE_BYTES + TAG_SIZE_BYTES).toLong()) {
            throw KeystoreCorruptionException("Encrypted payload is truncated")
        }
        val parentDir = destination.parentFile
            ?: throw IOException("Missing parent directory for decrypted file")
        if (!parentDir.exists() && !parentDir.mkdirs() && !parentDir.isDirectory) {
            throw IOException("Failed to create parent directory for decrypted file")
        }
        val normalizedExpectedSha256 = expectedSha256Hex?.trim()?.lowercase(java.util.Locale.ROOT)
        val digest = if (normalizedExpectedSha256 != null) {
            MessageDigest.getInstance(SHA_256_ALGORITHM)
        } else {
            null
        }
        val stagingFile = File(parentDir, "${destination.name}.${UUID.randomUUID()}.tmp")
        val prefixHeader = ByteArray(CHUNKED_AEAD_HEADER_SIZE_BYTES)
        var moved = false
        onStagingFileCreated?.invoke(stagingFile)
        try {
            FileInputStream(source).use { input ->
                readFullyOrThrowCorrupted(input, prefixHeader, CHUNKED_AEAD_HEADER_SIZE_BYTES)
                val secretKey = SecretKeySpec(key, AES_ALGORITHM)
                FileOutputStream(stagingFile).use { output ->
                    when {
                        hasChunkedV3Magic(prefixHeader) -> {
                            if (associatedData.isEmpty()) {
                                throw KeystoreCorruptionException("Missing required associated data for v3 payload")
                            }
                            openChunkedStreamToOutput(
                                header = prefixHeader,
                                input = input,
                                secretKey = secretKey,
                                output = output,
                                associatedData = associatedData,
                                digest = digest,
                                checkCancellation = checkCancellation,
                            )
                        }
                        hasChunkedV2Magic(prefixHeader) -> {
                            if (!allowLegacyUnboundAad && associatedData.isNotEmpty()) {
                                throw KeystoreCorruptionException("Legacy payload missing required associated data")
                            }
                            openChunkedStreamToOutput(
                                header = prefixHeader,
                                input = input,
                                secretKey = secretKey,
                                output = output,
                                associatedData = ByteArray(0),
                                digest = digest,
                                checkCancellation = checkCancellation,
                            )
                        }
                        hasSingleShotV3Magic(prefixHeader) -> {
                            if (associatedData.isEmpty()) {
                                throw KeystoreCorruptionException("Missing required associated data for v3 payload")
                            }
                            openSingleShotV3StreamToOutput(
                                prefixBytes = prefixHeader,
                                input = input,
                                secretKey = secretKey,
                                output = output,
                                associatedData = associatedData,
                                digest = digest,
                                checkCancellation = checkCancellation,
                            )
                        }
                        else -> {
                            if (!allowLegacyUnboundAad && associatedData.isNotEmpty()) {
                                throw KeystoreCorruptionException("Legacy payload missing required associated data")
                            }
                            openLegacyV1StreamToOutput(
                                prefixBytes = prefixHeader,
                                input = input,
                                secretKey = secretKey,
                                output = output,
                                digest = digest,
                                checkCancellation = checkCancellation,
                            )
                        }
                    }
                    output.flush()
                    if (syncToDisk) {
                        output.fd.sync()
                    }
                }
            }
            if (digest != null && normalizedExpectedSha256 != null) {
                val actualSha256 = toHexString(digest.digest())
                val matches = MessageDigest.isEqual(
                    actualSha256.toByteArray(Charsets.US_ASCII),
                    normalizedExpectedSha256.toByteArray(Charsets.US_ASCII),
                )
                if (!matches) {
                    throw KeystoreCorruptionException("Decrypted payload SHA-256 digest mismatch")
                }
            }
            moveFileAtomically(stagingFile, destination)
            moved = true
        } catch (error: KeystoreCorruptionException) {
            if (stagingFile.exists()) {
                stagingFile.delete()
            }
            throw error
        } catch (error: AEADBadTagException) {
            if (stagingFile.exists()) {
                stagingFile.delete()
            }
            throw KeystoreCorruptionException("Failed to decrypt AES-GCM payload", error)
        } catch (error: GeneralSecurityException) {
            if (stagingFile.exists()) {
                stagingFile.delete()
            }
            throw KeystoreCorruptionException("Failed to decrypt AES-GCM payload", error)
        } finally {
            Arrays.fill(prefixHeader, 0.toByte())
            if (!moved && stagingFile.exists()) {
                stagingFile.delete()
            }
            onStagingFileFinished?.invoke(stagingFile)
        }
    }

    private fun openChunked(
        combined: ByteArray,
        key: ByteArray,
        associatedData: ByteArray,
    ): ByteArray {
        val header = combined.copyOfRange(0, CHUNKED_AEAD_HEADER_SIZE_BYTES)
        val chunkSize = readBigEndianInt(header, 8)
        if (chunkSize !in MIN_CHUNKED_AEAD_CHUNK_SIZE_BYTES..MAX_CHUNKED_AEAD_CHUNK_SIZE_BYTES) {
            Arrays.fill(header, 0.toByte())
            throw KeystoreCorruptionException("Unsupported chunk size in encrypted payload")
        }
        val payloadBytes = combined.size - CHUNKED_AEAD_HEADER_SIZE_BYTES
        if (payloadBytes < TAG_SIZE_BYTES) {
            Arrays.fill(header, 0.toByte())
            throw KeystoreCorruptionException("Encrypted payload is truncated")
        }
        val encryptedChunkMaxSizeLong = chunkSize.toLong() + TAG_SIZE_BYTES.toLong()
        val chunkCountLong = (payloadBytes.toLong() + encryptedChunkMaxSizeLong - 1L) / encryptedChunkMaxSizeLong
        val lastChunkEncryptedSizeLong = payloadBytes.toLong() - (chunkCountLong - 1L) * encryptedChunkMaxSizeLong
        if (lastChunkEncryptedSizeLong < TAG_SIZE_BYTES.toLong() || chunkCountLong > Int.MAX_VALUE.toLong()) {
            Arrays.fill(header, 0.toByte())
            throw KeystoreCorruptionException("Encrypted payload is truncated")
        }
        val expectedPlaintextSizeLong = payloadBytes.toLong() - chunkCountLong * TAG_SIZE_BYTES.toLong()
        if (expectedPlaintextSizeLong < 0L || expectedPlaintextSizeLong > Int.MAX_VALUE.toLong()) {
            Arrays.fill(header, 0.toByte())
            throw KeystoreCorruptionException("Encrypted payload is truncated")
        }
        val encryptedChunkMaxSize = encryptedChunkMaxSizeLong.toInt()
        val chunkCount = chunkCountLong.toInt()
        val lastChunkEncryptedSize = lastChunkEncryptedSizeLong.toInt()
        val expectedPlaintextSize = expectedPlaintextSizeLong.toInt()
        val plaintext = ByteArray(expectedPlaintextSize)
        val baseNonce = header.copyOfRange(12, CHUNKED_AEAD_HEADER_SIZE_BYTES)
        val chunkNonce = ByteArray(IV_SIZE_BYTES)
        val chunkAad = ByteArray(CHUNKED_AEAD_AAD_SIZE_BYTES + associatedData.size)
        val secretKey = SecretKeySpec(key, AES_ALGORITHM)
        var succeeded = false
        try {
            val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
            var outOffset = 0
            for (chunkIndex in 0 until chunkCount) {
                val isFinal = chunkIndex == chunkCount - 1
                val inOffset = CHUNKED_AEAD_HEADER_SIZE_BYTES + chunkIndex * encryptedChunkMaxSize
                val inLength = if (isFinal) lastChunkEncryptedSize else encryptedChunkMaxSize
                deriveChunkNonce(baseNonce, chunkIndex.toLong(), chunkNonce)
                populateChunkAad(header, chunkIndex.toLong(), isFinal, associatedData, chunkAad)
                cipher.init(Cipher.DECRYPT_MODE, secretKey, GCMParameterSpec(TAG_SIZE_BITS, chunkNonce))
                cipher.updateAAD(chunkAad)
                val written = cipher.doFinal(combined, inOffset, inLength, plaintext, outOffset)
                outOffset += written
            }
            succeeded = true
            return if (outOffset == plaintext.size) plaintext else plaintext.copyOf(outOffset)
        } catch (error: GeneralSecurityException) {
            throw KeystoreCorruptionException("Failed to decrypt AES-GCM payload", error)
        } finally {
            Arrays.fill(header, 0.toByte())
            Arrays.fill(baseNonce, 0.toByte())
            Arrays.fill(chunkNonce, 0.toByte())
            Arrays.fill(chunkAad, 0.toByte())
            if (!succeeded) {
                Arrays.fill(plaintext, 0.toByte())
            }
        }
    }

    private fun openChunkedStreamToOutput(
        header: ByteArray,
        input: InputStream,
        secretKey: SecretKeySpec,
        output: OutputStream,
        associatedData: ByteArray,
        digest: MessageDigest?,
        checkCancellation: () -> Unit = {},
    ) {
        val chunkSize = readBigEndianInt(header, 8)
        if (chunkSize !in MIN_CHUNKED_AEAD_CHUNK_SIZE_BYTES..MAX_CHUNKED_AEAD_CHUNK_SIZE_BYTES) {
            throw KeystoreCorruptionException("Unsupported chunk size in encrypted payload")
        }
        val encryptedChunkMaxSize = chunkSize + TAG_SIZE_BYTES
        val baseNonce = header.copyOfRange(12, CHUNKED_AEAD_HEADER_SIZE_BYTES)
        val chunkNonce = ByteArray(IV_SIZE_BYTES)
        val chunkAad = ByteArray(CHUNKED_AEAD_AAD_SIZE_BYTES + associatedData.size)
        val inputBuffer = ByteArray(encryptedChunkMaxSize)
        val outputBuffer = ByteArray(chunkSize + TAG_SIZE_BYTES)
        val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
        try {
            checkCancellation()
            var pendingByte = input.read()
            if (pendingByte < 0) {
                throw KeystoreCorruptionException("Encrypted payload is truncated")
            }
            var chunkIndex = 0L
            while (true) {
                checkCancellation()
                if (chunkIndex > MAX_CHUNK_INDEX) {
                    throw KeystoreCorruptionException("Encrypted stream exceeds maximum supported chunk count")
                }
                var filled = 0
                if (pendingByte >= 0) {
                    inputBuffer[0] = pendingByte.toByte()
                    filled = 1
                    pendingByte = -1
                }
                while (filled < encryptedChunkMaxSize) {
                    val bytesRead = input.read(inputBuffer, filled, encryptedChunkMaxSize - filled)
                    if (bytesRead < 0) {
                        break
                    }
                    if (bytesRead > 0) {
                        filled += bytesRead
                    }
                }
                if (filled == encryptedChunkMaxSize) {
                    pendingByte = input.read()
                }
                val isFinal = pendingByte < 0
                if (filled < TAG_SIZE_BYTES) {
                    throw KeystoreCorruptionException("Encrypted payload is truncated")
                }
                deriveChunkNonce(baseNonce, chunkIndex, chunkNonce)
                populateChunkAad(header, chunkIndex, isFinal, associatedData, chunkAad)
                cipher.init(Cipher.DECRYPT_MODE, secretKey, GCMParameterSpec(TAG_SIZE_BITS, chunkNonce))
                cipher.updateAAD(chunkAad)
                val produced = cipher.doFinal(inputBuffer, 0, filled, outputBuffer, 0)
                if (produced > 0) {
                    digest?.update(outputBuffer, 0, produced)
                    output.write(outputBuffer, 0, produced)
                }
                if (isFinal) {
                    break
                }
                chunkIndex += 1L
            }
        } finally {
            Arrays.fill(baseNonce, 0.toByte())
            Arrays.fill(chunkNonce, 0.toByte())
            Arrays.fill(chunkAad, 0.toByte())
            Arrays.fill(inputBuffer, 0.toByte())
            Arrays.fill(outputBuffer, 0.toByte())
        }
    }

    private fun openSingleShotV3StreamToOutput(
        prefixBytes: ByteArray,
        input: InputStream,
        secretKey: SecretKeySpec,
        output: OutputStream,
        associatedData: ByteArray,
        digest: MessageDigest?,
        checkCancellation: () -> Unit = {},
    ) {
        val inputBuffer = ByteArray(STREAM_BUFFER_SIZE_BYTES)
        val outputBuffer = ByteArray(STREAM_BUFFER_SIZE_BYTES + TAG_SIZE_BYTES)
        try {
            checkCancellation()
            val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
            cipher.init(
                Cipher.DECRYPT_MODE,
                secretKey,
                GCMParameterSpec(TAG_SIZE_BITS, prefixBytes, SINGLE_SHOT_V3_MAGIC_SIZE_BYTES, IV_SIZE_BYTES),
            )
            cipher.updateAAD(singleShotV3Magic)
            cipher.updateAAD(associatedData)
            val initialCiphertextLength = prefixBytes.size - SINGLE_SHOT_V3_HEADER_SIZE_BYTES
            if (initialCiphertextLength > 0) {
                writeCipherUpdate(
                    cipher = cipher,
                    source = prefixBytes,
                    offset = SINGLE_SHOT_V3_HEADER_SIZE_BYTES,
                    length = initialCiphertextLength,
                    outputBuffer = outputBuffer,
                    output = output,
                    digest = digest,
                )
            }
            while (true) {
                checkCancellation()
                val bytesRead = input.read(inputBuffer)
                if (bytesRead < 0) {
                    break
                }
                if (bytesRead == 0) {
                    continue
                }
                writeCipherUpdate(
                    cipher = cipher,
                    source = inputBuffer,
                    offset = 0,
                    length = bytesRead,
                    outputBuffer = outputBuffer,
                    output = output,
                    digest = digest,
                )
            }
            checkCancellation()
            val finalNeeded = cipher.getOutputSize(0)
            if (finalNeeded <= outputBuffer.size) {
                val finalWritten = cipher.doFinal(outputBuffer, 0)
                if (finalWritten > 0) {
                    digest?.update(outputBuffer, 0, finalWritten)
                    output.write(outputBuffer, 0, finalWritten)
                }
            } else {
                val finalChunk = cipher.doFinal()
                try {
                    if (finalChunk.isNotEmpty()) {
                        digest?.update(finalChunk, 0, finalChunk.size)
                        output.write(finalChunk)
                    }
                } finally {
                    Arrays.fill(finalChunk, 0.toByte())
                }
            }
        } finally {
            Arrays.fill(inputBuffer, 0.toByte())
            Arrays.fill(outputBuffer, 0.toByte())
        }
    }

    private fun openLegacyV1StreamToOutput(
        prefixBytes: ByteArray,
        input: InputStream,
        secretKey: SecretKeySpec,
        output: OutputStream,
        digest: MessageDigest?,
        checkCancellation: () -> Unit = {},
    ) {
        val inputBuffer = ByteArray(STREAM_BUFFER_SIZE_BYTES)
        val outputBuffer = ByteArray(STREAM_BUFFER_SIZE_BYTES + TAG_SIZE_BYTES)
        try {
            checkCancellation()
            val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
            cipher.init(
                Cipher.DECRYPT_MODE,
                secretKey,
                GCMParameterSpec(TAG_SIZE_BITS, prefixBytes, 0, IV_SIZE_BYTES),
            )
            val initialCiphertextLength = prefixBytes.size - IV_SIZE_BYTES
            if (initialCiphertextLength > 0) {
                writeCipherUpdate(
                    cipher = cipher,
                    source = prefixBytes,
                    offset = IV_SIZE_BYTES,
                    length = initialCiphertextLength,
                    outputBuffer = outputBuffer,
                    output = output,
                    digest = digest,
                )
            }
            while (true) {
                checkCancellation()
                val bytesRead = input.read(inputBuffer)
                if (bytesRead < 0) {
                    break
                }
                if (bytesRead == 0) {
                    continue
                }
                writeCipherUpdate(
                    cipher = cipher,
                    source = inputBuffer,
                    offset = 0,
                    length = bytesRead,
                    outputBuffer = outputBuffer,
                    output = output,
                    digest = digest,
                )
            }
            checkCancellation()
            val finalNeeded = cipher.getOutputSize(0)
            if (finalNeeded <= outputBuffer.size) {
                val finalWritten = cipher.doFinal(outputBuffer, 0)
                if (finalWritten > 0) {
                    digest?.update(outputBuffer, 0, finalWritten)
                    output.write(outputBuffer, 0, finalWritten)
                }
            } else {
                val finalChunk = cipher.doFinal()
                try {
                    if (finalChunk.isNotEmpty()) {
                        digest?.update(finalChunk, 0, finalChunk.size)
                        output.write(finalChunk)
                    }
                } finally {
                    Arrays.fill(finalChunk, 0.toByte())
                }
            }
        } finally {
            Arrays.fill(inputBuffer, 0.toByte())
            Arrays.fill(outputBuffer, 0.toByte())
        }
    }

    private fun writeCipherUpdate(
        cipher: Cipher,
        source: ByteArray,
        offset: Int,
        length: Int,
        outputBuffer: ByteArray,
        output: OutputStream,
        digest: MessageDigest?,
    ) {
        val needed = cipher.getOutputSize(length)
        if (needed <= outputBuffer.size) {
            val produced = cipher.update(source, offset, length, outputBuffer, 0)
            if (produced > 0) {
                digest?.update(outputBuffer, 0, produced)
                output.write(outputBuffer, 0, produced)
            }
        } else {
            val chunk = cipher.update(source, offset, length)
            if (chunk != null && chunk.isNotEmpty()) {
                try {
                    digest?.update(chunk, 0, chunk.size)
                    output.write(chunk)
                } finally {
                    Arrays.fill(chunk, 0.toByte())
                }
            }
        }
    }

    private fun readFullyOrThrowCorrupted(
        input: InputStream,
        destination: ByteArray,
        length: Int,
    ) {
        var totalRead = 0
        while (totalRead < length) {
            val chunkRead = input.read(destination, totalRead, length - totalRead)
            if (chunkRead < 0) {
                throw KeystoreCorruptionException("Encrypted payload is truncated")
            }
            totalRead += chunkRead
        }
    }

    private fun hasMagicPrefix(bytes: ByteArray, magic: ByteArray): Boolean {
        if (bytes.size < magic.size) {
            return false
        }
        for (index in magic.indices) {
            if (bytes[index] != magic[index]) {
                return false
            }
        }
        return true
    }

    private fun hasChunkedV2Magic(bytes: ByteArray): Boolean =
        hasMagicPrefix(bytes, chunkedAeadV2Magic)

    private fun hasChunkedV3Magic(bytes: ByteArray): Boolean =
        hasMagicPrefix(bytes, chunkedAeadV3Magic)

    private fun hasSingleShotV3Magic(bytes: ByteArray): Boolean =
        hasMagicPrefix(bytes, singleShotV3Magic)

    private fun buildChunkedHeader(
        magic: ByteArray,
        chunkSizeBytes: Int,
        baseNonce: ByteArray,
    ): ByteArray {
        val header = ByteArray(CHUNKED_AEAD_HEADER_SIZE_BYTES)
        System.arraycopy(magic, 0, header, 0, magic.size)
        header[8] = (chunkSizeBytes ushr 24).toByte()
        header[9] = (chunkSizeBytes ushr 16).toByte()
        header[10] = (chunkSizeBytes ushr 8).toByte()
        header[11] = chunkSizeBytes.toByte()
        System.arraycopy(baseNonce, 0, header, 12, IV_SIZE_BYTES)
        return header
    }

    private fun readBigEndianInt(bytes: ByteArray, offset: Int): Int {
        return ((bytes[offset].toInt() and 0xFF) shl 24) or
            ((bytes[offset + 1].toInt() and 0xFF) shl 16) or
            ((bytes[offset + 2].toInt() and 0xFF) shl 8) or
            (bytes[offset + 3].toInt() and 0xFF)
    }

    private fun deriveChunkNonce(
        baseNonce: ByteArray,
        chunkIndex: Long,
        destination: ByteArray,
    ) {
        System.arraycopy(baseNonce, 0, destination, 0, IV_SIZE_BYTES)
        destination[8] = (destination[8].toInt() xor ((chunkIndex ushr 24).toInt() and 0xFF)).toByte()
        destination[9] = (destination[9].toInt() xor ((chunkIndex ushr 16).toInt() and 0xFF)).toByte()
        destination[10] = (destination[10].toInt() xor ((chunkIndex ushr 8).toInt() and 0xFF)).toByte()
        destination[11] = (destination[11].toInt() xor (chunkIndex.toInt() and 0xFF)).toByte()
    }

    private fun populateChunkAad(
        header: ByteArray,
        chunkIndex: Long,
        isFinal: Boolean,
        associatedData: ByteArray,
        destination: ByteArray,
    ) {
        System.arraycopy(header, 0, destination, 0, CHUNKED_AEAD_HEADER_SIZE_BYTES)
        destination[24] = (chunkIndex ushr 56).toByte()
        destination[25] = (chunkIndex ushr 48).toByte()
        destination[26] = (chunkIndex ushr 40).toByte()
        destination[27] = (chunkIndex ushr 32).toByte()
        destination[28] = (chunkIndex ushr 24).toByte()
        destination[29] = (chunkIndex ushr 16).toByte()
        destination[30] = (chunkIndex ushr 8).toByte()
        destination[31] = chunkIndex.toByte()
        destination[32] = if (isFinal) 1.toByte() else 0.toByte()
        if (associatedData.isNotEmpty()) {
            System.arraycopy(
                associatedData,
                0,
                destination,
                CHUNKED_AEAD_AAD_SIZE_BYTES,
                associatedData.size,
            )
        }
    }

    private fun moveFileAtomically(source: File, destination: File) {
        try {
            Files.move(
                source.toPath(),
                destination.toPath(),
                StandardCopyOption.REPLACE_EXISTING,
                StandardCopyOption.ATOMIC_MOVE,
            )
        } catch (_: AtomicMoveNotSupportedException) {
            Files.move(
                source.toPath(),
                destination.toPath(),
                StandardCopyOption.REPLACE_EXISTING,
            )
        }
    }

    fun sha256Hex(bytes: ByteArray): String {
        val digest = MessageDigest.getInstance(SHA_256_ALGORITHM).digest(bytes)
        return toHexString(digest)
    }

    fun sha256Hex(stream: InputStream): String {
        val digest = MessageDigest.getInstance(SHA_256_ALGORITHM)
        val buffer = ByteArray(STREAM_BUFFER_SIZE_BYTES)
        try {
            while (true) {
                val bytesRead = stream.read(buffer)
                if (bytesRead < 0) {
                    break
                }
                if (bytesRead > 0) {
                    digest.update(buffer, 0, bytesRead)
                }
            }
            return toHexString(digest.digest())
        } finally {
            Arrays.fill(buffer, 0.toByte())
        }
    }

    private fun toHexString(bytes: ByteArray): String {
        val chars = CharArray(bytes.size * 2)
        for (index in bytes.indices) {
            val unsignedByte = bytes[index].toInt() and 0xFF
            chars[index * 2] = hexDigits[unsignedByte ushr 4]
            chars[index * 2 + 1] = hexDigits[unsignedByte and 0x0F]
        }
        return String(chars)
    }
}

object Pbkdf2Crypto {
    const val ITERATIONS = 210_000
    const val LEGACY_ITERATIONS = 10_000
    const val MIN_ITERATIONS = 10_000
    const val MAX_ITERATIONS = 1_000_000

    private const val PBKDF2_ALGORITHM = "PBKDF2WithHmacSHA256"
    private const val SHA_256_ALGORITHM = "SHA-256"
    private const val DERIVED_KEY_BITS = 256

    fun derivePbkdf2Sha256(
        pin: String,
        salt: ByteArray,
        iterations: Int = ITERATIONS,
    ): ByteArray {
        require(salt.isNotEmpty()) { "PBKDF2 salt must not be empty" }
        require(iterations in MIN_ITERATIONS..MAX_ITERATIONS) {
            "PBKDF2 iterations must be within allowed bounds"
        }
        val passwordChars = pin.toCharArray()
        val keySpec = PBEKeySpec(passwordChars, salt, iterations, DERIVED_KEY_BITS)
        try {
            val keyFactory = SecretKeyFactory.getInstance(PBKDF2_ALGORITHM)
            return keyFactory.generateSecret(keySpec).encoded
        } finally {
            keySpec.clearPassword()
            Arrays.fill(passwordChars, '\u0000')
        }
    }

    fun deriveLegacySha256Loop(
        pin: String,
        salt: ByteArray,
        iterations: Int = LEGACY_ITERATIONS,
    ): ByteArray {
        val digest = MessageDigest.getInstance(SHA_256_ALGORITHM)
        val pinBytes = pin.toByteArray(Charsets.UTF_8)
        try {
            digest.update(salt)
            digest.update(pinBytes)
            var current = digest.digest()
            val effectiveIterations = iterations.coerceAtLeast(1)
            for (iteration in 1 until effectiveIterations) {
                digest.update(salt)
                digest.update(current)
                current = digest.digest()
            }
            return current
        } finally {
            Arrays.fill(pinBytes, 0.toByte())
        }
    }

    fun constantTimeEquals(left: ByteArray, right: ByteArray): Boolean {
        return MessageDigest.isEqual(left, right)
    }
}

enum class BiometricGateDomain(internal val keyAlias: String) {
    VAULT("com.keben.biometric.strong.gate.vault"),
    PASSCODE("com.keben.biometric.strong.gate.passcode"),
}

sealed class BiometricCryptoPrepareResult {
    data class Ready(val cryptoObject: BiometricPrompt.CryptoObject) : BiometricCryptoPrepareResult()
    data object InvalidatedByEnrollment : BiometricCryptoPrepareResult()
    data object Unavailable : BiometricCryptoPrepareResult()
}

internal interface BiometricStrongGate {
    fun prepareCryptoObject(
        domain: BiometricGateDomain,
        allowRegenerateOnInvalidation: Boolean,
    ): BiometricCryptoPrepareResult
    fun prepareDecryptCryptoObject(
        domain: BiometricGateDomain,
        iv: ByteArray,
    ): BiometricCryptoPrepareResult = BiometricCryptoPrepareResult.Unavailable
    fun verifyAuthenticatedResult(cryptoObject: BiometricPrompt.CryptoObject?): Boolean
    fun wrapSecretWithAuthenticatedCipher(
        cryptoObject: BiometricPrompt.CryptoObject?,
        plaintext: ByteArray,
        associatedData: ByteArray = ByteArray(0),
    ): Pair<ByteArray, ByteArray>? = null
    fun unwrapSecretWithAuthenticatedCipher(
        cryptoObject: BiometricPrompt.CryptoObject?,
        ciphertext: ByteArray,
        associatedData: ByteArray = ByteArray(0),
    ): ByteArray? = null
    fun wrapSecretDirectIfSupported(
        domain: BiometricGateDomain,
        plaintext: ByteArray,
        associatedData: ByteArray = ByteArray(0),
    ): Pair<ByteArray, ByteArray>? = null
    fun isGateKeyValid(domain: BiometricGateDomain): Boolean = true
    fun resetGateKey(domain: BiometricGateDomain): Boolean
}

internal interface BiometricKeyStoreBackend {
    fun loadExistingKey(alias: String): SecretKey?
    fun deleteKeyBestEffort(alias: String)
    fun generateStrongBiometricKey(alias: String): SecretKey
    fun initEncryptCipher(secretKey: SecretKey): Cipher
    fun initDecryptCipher(secretKey: SecretKey, iv: ByteArray): Cipher {
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(
            Cipher.DECRYPT_MODE,
            secretKey,
            GCMParameterSpec(AesGcmCrypto.TAG_SIZE_BITS, iv),
        )
        return cipher
    }
}

internal class KeystoreBackedBiometricStrongGate(
    private val backend: BiometricKeyStoreBackend,
) : BiometricStrongGate {
    private val gateLock = Any()

    override fun prepareCryptoObject(
        domain: BiometricGateDomain,
        allowRegenerateOnInvalidation: Boolean,
    ): BiometricCryptoPrepareResult {
        synchronized(gateLock) {
            return try {
                val existingKey = backend.loadExistingKey(domain.keyAlias)
                if (existingKey == null && !allowRegenerateOnInvalidation) {
                    return BiometricCryptoPrepareResult.InvalidatedByEnrollment
                }
                val secretKey = existingKey ?: backend.generateStrongBiometricKey(domain.keyAlias)
                try {
                    val cipher = backend.initEncryptCipher(secretKey)
                    BiometricCryptoPrepareResult.Ready(BiometricPrompt.CryptoObject(cipher))
                } catch (_: KeyPermanentlyInvalidatedException) {
                    if (!allowRegenerateOnInvalidation) {
                        return BiometricCryptoPrepareResult.InvalidatedByEnrollment
                    }
                    backend.deleteKeyBestEffort(domain.keyAlias)
                    val regenerated = backend.generateStrongBiometricKey(domain.keyAlias)
                    val cipher = backend.initEncryptCipher(regenerated)
                    BiometricCryptoPrepareResult.Ready(BiometricPrompt.CryptoObject(cipher))
                }
            } catch (_: KeyPermanentlyInvalidatedException) {
                BiometricCryptoPrepareResult.InvalidatedByEnrollment
            } catch (_: Exception) {
                BiometricCryptoPrepareResult.Unavailable
            }
        }
    }

    override fun prepareDecryptCryptoObject(
        domain: BiometricGateDomain,
        iv: ByteArray,
    ): BiometricCryptoPrepareResult {
        synchronized(gateLock) {
            if (iv.size != AesGcmCrypto.IV_SIZE_BYTES) {
                return BiometricCryptoPrepareResult.Unavailable
            }
            return try {
                val existingKey = backend.loadExistingKey(domain.keyAlias)
                    ?: return BiometricCryptoPrepareResult.InvalidatedByEnrollment
                val cipher = backend.initDecryptCipher(existingKey, iv)
                BiometricCryptoPrepareResult.Ready(BiometricPrompt.CryptoObject(cipher))
            } catch (_: KeyPermanentlyInvalidatedException) {
                BiometricCryptoPrepareResult.InvalidatedByEnrollment
            } catch (_: Exception) {
                BiometricCryptoPrepareResult.Unavailable
            }
        }
    }

    override fun verifyAuthenticatedResult(cryptoObject: BiometricPrompt.CryptoObject?): Boolean {
        val cipher = cryptoObject?.cipher ?: return false
        val challenge = AesGcmCrypto.generateRandomBytes(CHALLENGE_SIZE_BYTES)
        return try {
            val sealed = cipher.doFinal(challenge)
            val verified = sealed.isNotEmpty()
            Arrays.fill(sealed, 0.toByte())
            verified
        } catch (_: Exception) {
            false
        } finally {
            Arrays.fill(challenge, 0.toByte())
        }
    }

    override fun wrapSecretWithAuthenticatedCipher(
        cryptoObject: BiometricPrompt.CryptoObject?,
        plaintext: ByteArray,
        associatedData: ByteArray,
    ): Pair<ByteArray, ByteArray>? {
        val cipher = cryptoObject?.cipher ?: return null
        return try {
            val iv = cipher.iv?.copyOf() ?: return null
            if (iv.size != AesGcmCrypto.IV_SIZE_BYTES) {
                return null
            }
            if (associatedData.isNotEmpty()) {
                cipher.updateAAD(associatedData)
            }
            val ciphertext = cipher.doFinal(plaintext)
            if (ciphertext.isEmpty()) {
                null
            } else {
                iv to ciphertext
            }
        } catch (_: Exception) {
            null
        }
    }

    override fun unwrapSecretWithAuthenticatedCipher(
        cryptoObject: BiometricPrompt.CryptoObject?,
        ciphertext: ByteArray,
        associatedData: ByteArray,
    ): ByteArray? {
        val cipher = cryptoObject?.cipher ?: return null
        return try {
            if (associatedData.isNotEmpty()) {
                cipher.updateAAD(associatedData)
            }
            val plaintext = cipher.doFinal(ciphertext)
            if (plaintext.isEmpty()) {
                null
            } else {
                plaintext
            }
        } catch (_: Exception) {
            null
        }
    }

    override fun wrapSecretDirectIfSupported(
        domain: BiometricGateDomain,
        plaintext: ByteArray,
        associatedData: ByteArray,
    ): Pair<ByteArray, ByteArray>? {
        synchronized(gateLock) {
            return try {
                val existingKey = backend.loadExistingKey(domain.keyAlias) ?: return null
                val cipher = backend.initEncryptCipher(existingKey)
                val iv = cipher.iv?.copyOf() ?: return null
                if (iv.size != AesGcmCrypto.IV_SIZE_BYTES) {
                    return null
                }
                if (associatedData.isNotEmpty()) {
                    cipher.updateAAD(associatedData)
                }
                val ciphertext = cipher.doFinal(plaintext)
                if (ciphertext.isEmpty()) null else iv to ciphertext
            } catch (_: UserNotAuthenticatedException) {
                null
            } catch (_: KeyPermanentlyInvalidatedException) {
                null
            } catch (_: Exception) {
                null
            }
        }
    }

    override fun isGateKeyValid(domain: BiometricGateDomain): Boolean {
        synchronized(gateLock) {
            return try {
                val existingKey = backend.loadExistingKey(domain.keyAlias) ?: return false
                backend.initEncryptCipher(existingKey)
                true
            } catch (_: KeyPermanentlyInvalidatedException) {
                false
            } catch (_: Exception) {
                false
            }
        }
    }

    override fun resetGateKey(domain: BiometricGateDomain): Boolean {
        synchronized(gateLock) {
            return try {
                backend.deleteKeyBestEffort(domain.keyAlias)
                backend.generateStrongBiometricKey(domain.keyAlias)
                true
            } catch (_: Exception) {
                false
            }
        }
    }

    companion object {
        private const val CHALLENGE_SIZE_BYTES = 32
    }
}

internal object AndroidKeystoreBiometricStrongGate : BiometricStrongGate {
    private const val ANDROID_KEYSTORE_PROVIDER = "AndroidKeyStore"
    private const val AES_GCM_TRANSFORMATION = "AES/GCM/NoPadding"

    private val delegate = KeystoreBackedBiometricStrongGate(
        backend = object : BiometricKeyStoreBackend {
            override fun loadExistingKey(alias: String): SecretKey? {
                val keyStore = loadKeyStore()
                return keyStore.getKey(alias, null) as? SecretKey
            }

            override fun deleteKeyBestEffort(alias: String) {
                val keyStore = loadKeyStore()
                try {
                    if (keyStore.containsAlias(alias)) {
                        keyStore.deleteEntry(alias)
                    }
                } catch (_: Exception) {
                }
            }

            override fun generateStrongBiometricKey(alias: String): SecretKey {
                return createStrongBiometricKey(alias)
            }

            override fun initEncryptCipher(secretKey: SecretKey): Cipher {
                val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
                cipher.init(Cipher.ENCRYPT_MODE, secretKey)
                return cipher
            }

            override fun initDecryptCipher(secretKey: SecretKey, iv: ByteArray): Cipher {
                val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
                cipher.init(
                    Cipher.DECRYPT_MODE,
                    secretKey,
                    GCMParameterSpec(AesGcmCrypto.TAG_SIZE_BITS, iv),
                )
                return cipher
            }
        },
    )

    override fun prepareCryptoObject(
        domain: BiometricGateDomain,
        allowRegenerateOnInvalidation: Boolean,
    ): BiometricCryptoPrepareResult {
        return delegate.prepareCryptoObject(
            domain = domain,
            allowRegenerateOnInvalidation = allowRegenerateOnInvalidation,
        )
    }

    override fun prepareDecryptCryptoObject(
        domain: BiometricGateDomain,
        iv: ByteArray,
    ): BiometricCryptoPrepareResult {
        return delegate.prepareDecryptCryptoObject(
            domain = domain,
            iv = iv,
        )
    }

    override fun verifyAuthenticatedResult(cryptoObject: BiometricPrompt.CryptoObject?): Boolean {
        return delegate.verifyAuthenticatedResult(cryptoObject)
    }

    override fun wrapSecretWithAuthenticatedCipher(
        cryptoObject: BiometricPrompt.CryptoObject?,
        plaintext: ByteArray,
        associatedData: ByteArray,
    ): Pair<ByteArray, ByteArray>? {
        return delegate.wrapSecretWithAuthenticatedCipher(
            cryptoObject = cryptoObject,
            plaintext = plaintext,
            associatedData = associatedData,
        )
    }

    override fun unwrapSecretWithAuthenticatedCipher(
        cryptoObject: BiometricPrompt.CryptoObject?,
        ciphertext: ByteArray,
        associatedData: ByteArray,
    ): ByteArray? {
        return delegate.unwrapSecretWithAuthenticatedCipher(
            cryptoObject = cryptoObject,
            ciphertext = ciphertext,
            associatedData = associatedData,
        )
    }

    override fun wrapSecretDirectIfSupported(
        domain: BiometricGateDomain,
        plaintext: ByteArray,
        associatedData: ByteArray,
    ): Pair<ByteArray, ByteArray>? {
        return delegate.wrapSecretDirectIfSupported(
            domain = domain,
            plaintext = plaintext,
            associatedData = associatedData,
        )
    }

    override fun isGateKeyValid(domain: BiometricGateDomain): Boolean {
        return delegate.isGateKeyValid(domain)
    }

    override fun resetGateKey(domain: BiometricGateDomain): Boolean {
        return delegate.resetGateKey(domain)
    }

    private fun loadKeyStore(): KeyStore {
        return KeyStore.getInstance(ANDROID_KEYSTORE_PROVIDER).apply {
            load(null)
        }
    }

    @Suppress("DEPRECATION")
    private fun createStrongBiometricKey(alias: String): SecretKey {
        val keyGenerator = KeyGenerator.getInstance(
            KeyProperties.KEY_ALGORITHM_AES,
            ANDROID_KEYSTORE_PROVIDER,
        )
        val builder = KeyGenParameterSpec.Builder(
            alias,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(AesGcmCrypto.KEY_SIZE_BITS)
            .setRandomizedEncryptionRequired(true)
            .setUserAuthenticationRequired(true)
            .setInvalidatedByBiometricEnrollment(true)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            builder.setUserAuthenticationParameters(0, KeyProperties.AUTH_BIOMETRIC_STRONG)
        } else {
            builder.setUserAuthenticationValidityDurationSeconds(-1)
        }
        keyGenerator.init(builder.build())
        return keyGenerator.generateKey()
    }
}
