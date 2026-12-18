package com.keben.app.core.security

import android.content.Context
import android.os.UserManager
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import android.security.keystore.UserNotAuthenticatedException
import java.io.File
import java.io.FileInputStream
import java.io.FileNotFoundException
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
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
    private val appContext: Context = context.applicationContext ?: context
    private val storeLock = Any()
    private val cachedKeys = ConcurrentHashMap<String, SecretKey>()

    @Volatile
    private var cachedCanonicalRootPath: String? = null

    @Volatile
    private var cachedCanonicalRootDir: File? = null

    @Volatile
    private var cachedCanonicalRootNioPath: Path? = null

    init {
        initializeCanonicalRootIfUnlocked()
    }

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
            if (targetFile.exists() && !targetFile.delete() && targetFile.exists()) {
                throw IOException("Failed to delete keystore entry")
            }
        }
    }

    private fun initializeCanonicalRootIfUnlocked() {
        try {
            val userManager = appContext.getSystemService(UserManager::class.java)
            if (userManager != null && !userManager.isUserUnlocked) {
                return
            }
            val baseDir = appContext.noBackupFilesDir ?: return
            val rootDir = File(baseDir, ROOT_DIRECTORY_NAME)
            val canonicalPath = rootDir.canonicalPath
            cachedCanonicalRootPath = canonicalPath
            cachedCanonicalRootDir = File(canonicalPath)
            cachedCanonicalRootNioPath = Paths.get(canonicalPath)
        } catch (_: Throwable) {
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

    private const val AES_ALGORITHM = "AES"
    private const val AES_GCM_TRANSFORMATION = "AES/GCM/NoPadding"
    private const val SHA_256_ALGORITHM = "SHA-256"

    private val secureRandom = SecureRandom()
    private val hexDigits = charArrayOf(
        '0', '1', '2', '3', '4', '5', '6', '7',
        '8', '9', 'a', 'b', 'c', 'd', 'e', 'f',
    )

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

    fun seal(plaintext: ByteArray, key: ByteArray): ByteArray {
        require(key.size == KEY_SIZE_BYTES) { "AES-256 key must be 32 bytes" }
        val iv = generateRandomBytes(IV_SIZE_BYTES)
        val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
        val secretKey = SecretKeySpec(key, AES_ALGORITHM)
        cipher.init(Cipher.ENCRYPT_MODE, secretKey, GCMParameterSpec(TAG_SIZE_BITS, iv))
        val expectedOutputSize = maxOf(
            cipher.getOutputSize(plaintext.size),
            plaintext.size + TAG_SIZE_BYTES,
        )
        val combined = ByteArray(IV_SIZE_BYTES + expectedOutputSize)
        System.arraycopy(iv, 0, combined, 0, IV_SIZE_BYTES)
        val written = cipher.doFinal(plaintext, 0, plaintext.size, combined, IV_SIZE_BYTES)
        val totalSize = IV_SIZE_BYTES + written
        return if (totalSize == combined.size) combined else combined.copyOf(totalSize)
    }

    fun open(combined: ByteArray, key: ByteArray): ByteArray {
        require(key.size == KEY_SIZE_BYTES) { "AES-256 key must be 32 bytes" }
        if (combined.size < IV_SIZE_BYTES + TAG_SIZE_BYTES) {
            throw KeystoreCorruptionException("Encrypted payload is truncated")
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
    ): StreamSealResult {
        require(key.size == KEY_SIZE_BYTES) { "AES-256 key must be 32 bytes" }
        val parentDir = destination.parentFile
            ?: throw IOException("Missing parent directory for encrypted file")
        if (!parentDir.exists() && !parentDir.mkdirs() && !parentDir.isDirectory) {
            throw IOException("Failed to create parent directory for encrypted file")
        }
        val stagingFile = File(parentDir, "${destination.name}.${UUID.randomUUID()}.tmp")
        val iv = generateRandomBytes(IV_SIZE_BYTES)
        val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
        val secretKey = SecretKeySpec(key, AES_ALGORITHM)
        cipher.init(Cipher.ENCRYPT_MODE, secretKey, GCMParameterSpec(TAG_SIZE_BITS, iv))
        val digest = MessageDigest.getInstance(SHA_256_ALGORITHM)
        val inputBuffer = ByteArray(STREAM_BUFFER_SIZE_BYTES)
        val outputBuffer = ByteArray(
            maxOf(
                cipher.getOutputSize(STREAM_BUFFER_SIZE_BYTES),
                STREAM_BUFFER_SIZE_BYTES + TAG_SIZE_BYTES,
            ),
        )
        var totalBytes = 0L
        var moved = false
        try {
            FileOutputStream(stagingFile).use { output ->
                output.write(iv)
                while (true) {
                    val bytesRead = input.read(inputBuffer)
                    if (bytesRead < 0) {
                        break
                    }
                    if (bytesRead == 0) {
                        continue
                    }
                    totalBytes += bytesRead.toLong()
                    digest.update(inputBuffer, 0, bytesRead)
                    val needed = cipher.getOutputSize(bytesRead)
                    if (needed <= outputBuffer.size) {
                        val produced = cipher.update(inputBuffer, 0, bytesRead, outputBuffer, 0)
                        if (produced > 0) {
                            output.write(outputBuffer, 0, produced)
                        }
                    } else {
                        val chunk = cipher.update(inputBuffer, 0, bytesRead)
                        if (chunk != null && chunk.isNotEmpty()) {
                            output.write(chunk)
                        }
                    }
                }
                val finalNeeded = cipher.getOutputSize(0)
                if (finalNeeded <= outputBuffer.size) {
                    val finalWritten = cipher.doFinal(outputBuffer, 0)
                    if (finalWritten > 0) {
                        output.write(outputBuffer, 0, finalWritten)
                    }
                } else {
                    val finalChunk = cipher.doFinal()
                    if (finalChunk.isNotEmpty()) {
                        output.write(finalChunk)
                    }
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
            Arrays.fill(iv, 0.toByte())
            Arrays.fill(inputBuffer, 0.toByte())
            Arrays.fill(outputBuffer, 0.toByte())
            if (!moved && stagingFile.exists()) {
                stagingFile.delete()
            }
        }
    }

    fun openToFile(
        source: File,
        key: ByteArray,
        destination: File,
        syncToDisk: Boolean = false,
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
        val stagingFile = File(parentDir, "${destination.name}.${UUID.randomUUID()}.tmp")
        val iv = ByteArray(IV_SIZE_BYTES)
        val inputBuffer = ByteArray(STREAM_BUFFER_SIZE_BYTES)
        val outputBuffer = ByteArray(STREAM_BUFFER_SIZE_BYTES + TAG_SIZE_BYTES)
        var moved = false
        try {
            FileInputStream(source).use { input ->
                var ivRead = 0
                while (ivRead < IV_SIZE_BYTES) {
                    val chunkRead = input.read(iv, ivRead, IV_SIZE_BYTES - ivRead)
                    if (chunkRead < 0) {
                        throw KeystoreCorruptionException("Encrypted payload is truncated")
                    }
                    ivRead += chunkRead
                }
                val cipher = Cipher.getInstance(AES_GCM_TRANSFORMATION)
                val secretKey = SecretKeySpec(key, AES_ALGORITHM)
                cipher.init(Cipher.DECRYPT_MODE, secretKey, GCMParameterSpec(TAG_SIZE_BITS, iv))
                FileOutputStream(stagingFile).use { output ->
                    while (true) {
                        val bytesRead = input.read(inputBuffer)
                        if (bytesRead < 0) {
                            break
                        }
                        if (bytesRead == 0) {
                            continue
                        }
                        val needed = cipher.getOutputSize(bytesRead)
                        if (needed <= outputBuffer.size) {
                            val produced = cipher.update(inputBuffer, 0, bytesRead, outputBuffer, 0)
                            if (produced > 0) {
                                output.write(outputBuffer, 0, produced)
                            }
                        } else {
                            val chunk = cipher.update(inputBuffer, 0, bytesRead)
                            if (chunk != null && chunk.isNotEmpty()) {
                                try {
                                    output.write(chunk)
                                } finally {
                                    Arrays.fill(chunk, 0.toByte())
                                }
                            }
                        }
                    }
                    val finalNeeded = cipher.getOutputSize(0)
                    if (finalNeeded <= outputBuffer.size) {
                        val finalWritten = cipher.doFinal(outputBuffer, 0)
                        if (finalWritten > 0) {
                            output.write(outputBuffer, 0, finalWritten)
                        }
                    } else {
                        val finalChunk = cipher.doFinal()
                        try {
                            if (finalChunk.isNotEmpty()) {
                                output.write(finalChunk)
                            }
                        } finally {
                            Arrays.fill(finalChunk, 0.toByte())
                        }
                    }
                    output.flush()
                    if (syncToDisk) {
                        output.fd.sync()
                    }
                }
            }
            moveFileAtomically(stagingFile, destination)
            moved = true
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
            Arrays.fill(iv, 0.toByte())
            Arrays.fill(inputBuffer, 0.toByte())
            Arrays.fill(outputBuffer, 0.toByte())
            if (!moved && stagingFile.exists()) {
                stagingFile.delete()
            }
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

    private const val PBKDF2_ALGORITHM = "PBKDF2WithHmacSHA256"
    private const val SHA_256_ALGORITHM = "SHA-256"
    private const val DERIVED_KEY_BITS = 256

    fun derivePbkdf2Sha256(
        pin: String,
        salt: ByteArray,
        iterations: Int = ITERATIONS,
    ): ByteArray {
        require(salt.isNotEmpty()) { "PBKDF2 salt must not be empty" }
        require(iterations > 0) { "PBKDF2 iterations must be positive" }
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
