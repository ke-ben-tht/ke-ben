package com.keben.app

import android.content.ContextWrapper
import android.security.keystore.KeyPermanentlyInvalidatedException
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricPrompt
import com.keben.app.app.AppContainer
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.security.AesGcmCrypto
import com.keben.app.core.security.AndroidBiometricAuthenticator
import com.keben.app.core.security.BiometricGateDomain
import com.keben.app.core.security.BiometricKeyStoreBackend
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.core.security.BiometricPromptExecutionResult
import com.keben.app.core.security.KeystoreBackedBiometricStrongGate
import com.keben.app.core.security.KeystoreCorruptionException
import com.keben.app.core.security.KeystoreLockedException
import com.keben.app.core.security.Pbkdf2Crypto
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.features.vault.AddEvidenceResult
import com.keben.app.features.vault.DefaultVaultImageProcessor
import com.keben.app.features.vault.EvidenceVaultStore
import com.keben.app.features.vault.PinHashAlgorithm
import com.keben.app.features.vault.StoredPinRecord
import com.keben.app.features.vault.VaultError
import com.keben.app.features.vault.VaultImageProcessor
import com.keben.app.features.vault.VaultItem
import com.keben.app.features.vault.VaultMasterKeyEnvelopeV2
import com.keben.app.features.vault.VaultPdfExporter
import com.keben.app.features.vault.VaultUnlockResult
import com.keben.app.core.security.ZeroableByteArrayOutputStream
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FilterOutputStream
import java.io.IOException
import java.nio.file.Files
import java.time.Instant
import java.util.Base64
import java.util.UUID
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import javax.crypto.AEADBadTagException
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.Runnable
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

private class InMemorySecureKeyValueStore : SecureKeyValueStore {
    private val storageLock = Any()
    private val entries = HashMap<String, ByteArray>()

    override fun loadItem(service: String, account: String): ByteArray? {
        synchronized(storageLock) {
            return entries[compositeKey(service, account)]?.copyOf()
        }
    }

    override fun saveItem(data: ByteArray, service: String, account: String) {
        synchronized(storageLock) {
            entries[compositeKey(service, account)] = data.copyOf()
        }
    }

    override fun deleteItem(service: String, account: String) {
        synchronized(storageLock) {
            entries.remove(compositeKey(service, account))
        }
    }

    private fun compositeKey(service: String, account: String): String {
        return "$service|$account"
    }
}

class EvidenceVaultStoreTest {
    private lateinit var sandboxRoot: File
    private lateinit var vaultRootDir: File
    private lateinit var tempDir: File
    private lateinit var secureStore: InMemorySecureKeyValueStore
    private lateinit var store: EvidenceVaultStore

    @Before
    fun setUp() {
        sandboxRoot = Files.createTempDirectory("keben-vault-tests-").toFile()
        vaultRootDir = File(sandboxRoot, "vault")
        tempDir = File(sandboxRoot, "temp")
        secureStore = InMemorySecureKeyValueStore()
        store = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
        )
    }

    @After
    fun tearDown() {
        sandboxRoot.deleteRecursively()
    }

    @Test
    fun setupPinAndUnlockRejectsInvalidFormatAndWrongPin() = runTest {
        assertFalse(store.hasPin.value)
        assertFalse(store.isUnlocked.value)

        assertThrowsVaultError(VaultError.InvalidPinFormat) {
            store.setupPinAndUnlock("123")
        }
        assertThrowsVaultError(VaultError.InvalidPinFormat) {
            store.setupPinAndUnlock("1234567890123")
        }
        assertThrowsVaultError(VaultError.InvalidPinFormat) {
            store.setupPinAndUnlock("12ab")
        }
        assertFalse(store.hasPin.value)
        assertFalse(store.isUnlocked.value)

        store.setupPinAndUnlock("2468")
        assertTrue(store.hasPin.value)
        assertTrue(store.isUnlocked.value)

        store.lock()
        assertFalse(store.isUnlocked.value)
        assertTrue(store.items.value.isEmpty())

        assertEquals(VaultUnlockResult.InvalidPin, store.unlockWithPin("0000"))
        assertFalse(store.isUnlocked.value)

        assertEquals(VaultUnlockResult.Unlocked, store.unlockWithPin("2468"))
        assertTrue(store.isUnlocked.value)
    }

    @Test
    fun setPinRollsBackMasterKeyEnvelopeWhenPersistPinFails() = runTest {
        val backingStore = InMemorySecureKeyValueStore()
        var failPinSave = false
        val failingPinStore = object : SecureKeyValueStore {
            override fun loadItem(service: String, account: String): ByteArray? =
                backingStore.loadItem(service, account)

            override fun saveItem(data: ByteArray, service: String, account: String) {
                if (failPinSave && account.startsWith(EvidenceVaultStore.PIN_ACCOUNT_PREFIX)) {
                    throw IOException("simulated pin write failure")
                }
                backingStore.saveItem(data, service, account)
            }

            override fun deleteItem(service: String, account: String) {
                backingStore.deleteItem(service, account)
            }
        }
        val testStore = EvidenceVaultStore(
            rootDir = File(sandboxRoot, "rollback-vault"),
            tempDir = File(sandboxRoot, "rollback-temp"),
            secureStore = failingPinStore,
            biometricsAvailable = { false },
        )

        testStore.setupPinAndUnlock("2468")
        val envelopeBefore = backingStore.loadItem(
            EvidenceVaultStore.KEYSTORE_SERVICE,
            EvidenceVaultStore.MASTER_KEY_V2_ACCOUNT_PREFIX,
        )
        assertNotNull(envelopeBefore)

        failPinSave = true
        assertThrowsVaultError(VaultError.CorruptedData) {
            testStore.setPin("5678")
        }
        failPinSave = false

        val envelopeAfter = backingStore.loadItem(
            EvidenceVaultStore.KEYSTORE_SERVICE,
            EvidenceVaultStore.MASTER_KEY_V2_ACCOUNT_PREFIX,
        )
        assertArrayEquals(envelopeBefore, envelopeAfter)

        testStore.lock()
        assertEquals(VaultUnlockResult.InvalidPin, testStore.unlockWithPin("5678"))
        assertEquals(VaultUnlockResult.Unlocked, testStore.unlockWithPin("2468"))
    }

    @Test
    fun pinUsesPbkdf2With210kIterationsAndMigratesLegacyRecord() = runTest {
        store.setPin("1357")
        val storedBytes = secureStore.loadItem(
            EvidenceVaultStore.KEYSTORE_SERVICE,
            EvidenceVaultStore.PIN_ACCOUNT_PREFIX,
        )
        assertNotNull(storedBytes)
        val record = KeBenJson.decodeFromString(
            StoredPinRecord.serializer(),
            requireNotNull(storedBytes).toString(Charsets.UTF_8),
        )
        assertEquals(PinHashAlgorithm.PBKDF2_SHA256, record.algorithm)
        assertEquals(210_000, record.iterations)
        assertEquals(32, Base64.getDecoder().decode(record.digest).size)
        assertEquals(16, Base64.getDecoder().decode(record.salt).size)

        val legacySalt = byteArrayOf(1, 2, 3, 4, 5, 6, 7, 8)
        val legacyDigest = Pbkdf2Crypto.deriveLegacySha256Loop(
            pin = "9876",
            salt = legacySalt,
            iterations = EvidenceVaultStore.LEGACY_PIN_HASH_ITERATIONS,
        )
        val legacyRecord = StoredPinRecord(
            algorithm = null,
            salt = Base64.getEncoder().encodeToString(legacySalt),
            iterations = 10_000,
            digest = Base64.getEncoder().encodeToString(legacyDigest),
        )
        val legacyJsonBytes = KeBenJson.encodeToString(StoredPinRecord.serializer(), legacyRecord)
            .toByteArray(Charsets.UTF_8)
        secureStore.saveItem(
            data = legacyJsonBytes,
            service = EvidenceVaultStore.KEYSTORE_SERVICE,
            account = EvidenceVaultStore.PIN_ACCOUNT_PREFIX,
        )

        assertEquals(VaultUnlockResult.Unlocked, store.unlockWithPin("9876"))
        assertTrue(store.isUnlocked.value)

        val upgradedBytes = secureStore.loadItem(
            EvidenceVaultStore.KEYSTORE_SERVICE,
            EvidenceVaultStore.PIN_ACCOUNT_PREFIX,
        )
        assertNotNull(upgradedBytes)
        val upgraded = KeBenJson.decodeFromString(
            StoredPinRecord.serializer(),
            requireNotNull(upgradedBytes).toString(Charsets.UTF_8),
        )
        assertEquals(PinHashAlgorithm.PBKDF2_SHA256, upgraded.algorithm)
        assertEquals(210_000, upgraded.iterations)
        assertEquals(32, Base64.getDecoder().decode(upgraded.digest).size)

        store.lock()
        assertEquals(VaultUnlockResult.Unlocked, store.unlockWithPin("9876"))
    }

    @Test
    fun encryptedRoundTripAndLockClearsItemsAndCachedMasterKey() = runTest {
        store.setupPinAndUnlock("4321")
        val payload = "fake-jpeg-bytes-for-test".toByteArray(Charsets.UTF_8)
        val expectedHash = EvidenceVaultStore.sha256Hex(payload)

        val result = store.addEvidence(
            data = payload,
            filename = "screen.jpg",
            mimeType = "image/jpeg",
            who = "Bạn A",
            platform = "Zalo",
            occurredNote = "Tin nhắn đe dọa",
            isSensitiveUnder18 = false,
        )

        val savedItem = (result as? AddEvidenceResult.Saved)?.item
            ?: throw AssertionError("Expected AddEvidenceResult.Saved")
        assertEquals(expectedHash, savedItem.sha256Hash)
        assertEquals(1, store.items.value.size)

        val encryptedFile = store.resolvedFile(savedItem.encryptedRelPath)
        assertTrue(encryptedFile.exists())
        assertFalse(encryptedFile.readBytes().contentEquals(payload))

        store.lock()
        assertFalse(store.isUnlocked.value)
        assertTrue(store.items.value.isEmpty())
        assertThrowsVaultError(VaultError.Locked) {
            store.decryptedData(savedItem)
        }

        assertEquals(VaultUnlockResult.Unlocked, store.unlockWithPin("4321"))
        assertEquals(1, store.items.value.size)
        val decrypted = store.decryptedData(savedItem)
        assertArrayEquals(payload, decrypted)

        store.lock()
        assertNull(
            secureStore.loadItem(
                EvidenceVaultStore.KEYSTORE_SERVICE,
                EvidenceVaultStore.MASTER_KEY_ACCOUNT_PREFIX,
            ),
        )
        secureStore.deleteItem(
            EvidenceVaultStore.KEYSTORE_SERVICE,
            EvidenceVaultStore.MASTER_KEY_ACCOUNT_PREFIX,
        )
        secureStore.deleteItem(
            EvidenceVaultStore.KEYSTORE_SERVICE,
            EvidenceVaultStore.MASTER_KEY_V2_ACCOUNT_PREFIX,
        )
        assertEquals(VaultUnlockResult.CorruptedData, store.unlockWithPin("4321"))
        assertFalse(store.isUnlocked.value)
    }

    @Test
    fun sensitiveUnder18WritesZeroDiskFilesAndZeroVaultItems() = runTest {
        store.setupPinAndUnlock("5555")
        val sensitivePayload = "sensitive-explicit-bytes".toByteArray(Charsets.UTF_8)
        val expectedHash = EvidenceVaultStore.sha256Hex(sensitivePayload)

        val byteResult = store.addEvidence(
            data = sensitivePayload,
            filename = "private.jpg",
            mimeType = "image/jpeg",
            who = "X",
            platform = "Zalo",
            occurredNote = "Cần hỗ trợ",
            isSensitiveUnder18 = true,
        )

        val blockedBytes = byteResult as? AddEvidenceResult.BlockedSensitiveUnder18
            ?: throw AssertionError("Expected AddEvidenceResult.BlockedSensitiveUnder18")
        assertEquals(expectedHash, blockedBytes.sha256Hash)
        assertTrue(blockedBytes.note.contains("dưới 18 tuổi"))
        assertTrue(store.items.value.isEmpty())

        val itemsDir = File(vaultRootDir, "items")
        val diskItems = itemsDir.listFiles()?.toList().orEmpty()
        assertTrue(diskItems.isEmpty())
        assertFalse(File(vaultRootDir, "manifest.enc").exists())
        assertTrue(tempDir.listFiles()?.toList().orEmpty().isEmpty())

        val streamResult = store.addEvidence(
            inputStream = ByteArrayInputStream(sensitivePayload),
            filename = "private-video.mp4",
            mimeType = "video/mp4",
            who = "X",
            platform = "Zalo",
            occurredNote = "Không lưu video",
            isSensitiveUnder18 = true,
        )
        val blockedStream = streamResult as? AddEvidenceResult.BlockedSensitiveUnder18
            ?: throw AssertionError("Expected AddEvidenceResult.BlockedSensitiveUnder18 from stream")
        assertEquals(expectedHash, blockedStream.sha256Hash)
        assertTrue(blockedStream.note.contains("dưới 18 tuổi"))
        assertTrue(store.items.value.isEmpty())
        assertTrue(itemsDir.listFiles()?.toList().orEmpty().isEmpty())
        assertFalse(File(vaultRootDir, "manifest.enc").exists())
        assertTrue(tempDir.listFiles()?.toList().orEmpty().isEmpty())

        val metaResult = store.recordSensitiveUnder18Metadata(
            sha256Hash = expectedHash,
            who = "X",
            platform = "Zalo",
            occurredNote = "Không lưu tệp",
        )
        val blockedMeta = metaResult as? AddEvidenceResult.BlockedSensitiveUnder18
            ?: throw AssertionError("Expected AddEvidenceResult.BlockedSensitiveUnder18 from metadata helper")
        assertEquals(expectedHash, blockedMeta.sha256Hash)
        assertTrue(store.items.value.isEmpty())
        assertTrue(itemsDir.listFiles()?.toList().orEmpty().isEmpty())
        assertFalse(File(vaultRootDir, "manifest.enc").exists())
    }

    @Test
    fun exportPackagePdfProducesValidPdfForImageAndVideo() = runTest {
        store.setupPinAndUnlock("7777")
        val pngHeader = byteArrayOf(
            0x89.toByte(), 0x50, 0x4E, 0x47,
            0x0D, 0x0A, 0x1A, 0x0A,
        )
        val imageResult = store.addEvidence(
            data = pngHeader,
            filename = "clip-note.png",
            mimeType = "image/png",
            who = "Bạn B",
            platform = "Facebook",
            occurredNote = "Ảnh chụp",
            isSensitiveUnder18 = false,
        )
        val videoResult = store.addEvidence(
            data = "synthetic-video-payload".toByteArray(Charsets.UTF_8),
            filename = "clip.mp4",
            mimeType = "video/mp4",
            who = "Bạn C",
            platform = "TikTok",
            occurredNote = "Video quay màn hình",
            isSensitiveUnder18 = false,
        )

        val imageItem = (imageResult as? AddEvidenceResult.Saved)?.item
            ?: throw AssertionError("Expected saved image item")
        val videoItem = (videoResult as? AddEvidenceResult.Saved)?.item
            ?: throw AssertionError("Expected saved video item")

        val exported = store.exportPackagePdfData(listOf(imageItem, videoItem))
        val pdfPrefix = "%PDF-".toByteArray(Charsets.US_ASCII)
        assertTrue(startsWithBytes(exported.data, pdfPrefix))
        assertEquals(64, exported.sha256.length)
        assertEquals(EvidenceVaultStore.sha256Hex(exported.data), exported.sha256)
        assertTrue(exported.filename.startsWith("KeBen-BangChung-"))
        assertTrue(exported.filename.endsWith(".pdf"))

        val pdfFile = store.writeShareablePdfFile(listOf(imageItem, videoItem))
        assertTrue(pdfFile.exists())
        assertTrue(startsWithBytes(pdfFile.readBytes(), pdfPrefix))
    }

    @Test
    fun biometricVaultRejectsSettingPinWithoutAuthAndAllowsAfterBiometricUnlock() = runTest {
        val lockedBiometricStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { true },
        )

        assertTrue(lockedBiometricStore.canUseBiometrics.value)
        assertFalse(lockedBiometricStore.hasPin.value)
        assertFalse(lockedBiometricStore.isUnlocked.value)

        assertThrowsVaultError(VaultError.ExistingDataRequiresAuth) {
            lockedBiometricStore.setPin("1234")
        }
        assertThrowsVaultError(VaultError.ExistingDataRequiresAuth) {
            lockedBiometricStore.configurePinFromSettings(currentPin = null, newPin = "1234")
        }
        assertThrowsVaultError(VaultError.ExistingDataRequiresAuth) {
            lockedBiometricStore.setupPinAndUnlock("1234")
        }
        assertFalse(lockedBiometricStore.hasPin.value)
        assertFalse(lockedBiometricStore.isUnlocked.value)

        val cancelledOutcome = lockedBiometricStore.unlockWithBiometrics { BiometricOutcome.CANCELLED }
        assertEquals(VaultUnlockResult.Failed, cancelledOutcome)
        assertFalse(lockedBiometricStore.isUnlocked.value)
        assertThrowsVaultError(VaultError.ExistingDataRequiresAuth) {
            lockedBiometricStore.configurePinFromSettings(currentPin = null, newPin = "1234")
        }

        val authenticatedBiometricStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { true },
        )
        val unlockedOutcome = authenticatedBiometricStore.unlockWithBiometrics { BiometricOutcome.SUCCESS }
        assertEquals(VaultUnlockResult.Unlocked, unlockedOutcome)
        assertTrue(authenticatedBiometricStore.isUnlocked.value)

        assertThrowsVaultError(VaultError.ExistingDataRequiresAuth) {
            authenticatedBiometricStore.setupPinAndUnlock("1234")
        }

        authenticatedBiometricStore.configurePinFromSettings(currentPin = null, newPin = "1234")
        assertTrue(authenticatedBiometricStore.hasPin.value)

        authenticatedBiometricStore.lock()
        assertFalse(authenticatedBiometricStore.isUnlocked.value)
        assertEquals(VaultUnlockResult.Unlocked, authenticatedBiometricStore.unlockWithPin("1234"))
        assertTrue(authenticatedBiometricStore.isUnlocked.value)
    }

    @Test
    fun configurePinFromSettingsAndRemovePinRequireCurrentPinAndBiometrics() = runTest {
        val pinOnlyStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
        )
        pinOnlyStore.setupPinAndUnlock("1234")
        pinOnlyStore.lock()

        val biometricStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { true },
        )

        assertThrowsVaultError(VaultError.Locked) {
            biometricStore.setPin("5678")
        }
        assertThrowsVaultError(VaultError.InvalidCurrentPin) {
            biometricStore.configurePinFromSettings(currentPin = null, newPin = "5678")
        }
        assertThrowsVaultError(VaultError.InvalidCurrentPin) {
            biometricStore.configurePinFromSettings(currentPin = "0000", newPin = "5678")
        }

        biometricStore.configurePinFromSettings(currentPin = "1234", newPin = "5678")
        assertFalse(biometricStore.verifyPin("1234"))
        assertTrue(biometricStore.verifyPin("5678"))

        assertThrowsVaultError(VaultError.BiometricsRequiredToRemovePin) {
            pinOnlyStore.removePin("5678")
        }
        assertThrowsVaultError(VaultError.InvalidCurrentPin) {
            biometricStore.removePin("0000")
        }

        biometricStore.removePin("5678")
        assertFalse(biometricStore.hasPin.value)
    }

    @Test
    fun lockSweepsStaleAndFreshTemporaryMediaAndPdfArtifacts() = runTest {
        tempDir.mkdirs()
        val token = UUID.randomUUID().toString()
        val staleThumb = File(tempDir, "keben-vthumb-$token.jpg")
        val stalePicked = File(tempDir, "keben-picked-$token.mp4")
        val stalePdf = File(tempDir, "KeBen-BangChung-$token.pdf")
        val freshThumb = File(tempDir, "keben-vthumb-fresh-$token.jpg")
        val freshPicked = File(tempDir, "keben-picked-fresh-$token.mp4")
        val freshPdf = File(tempDir, "KeBen-BangChung-fresh-$token.pdf")
        val unrelated = File(tempDir, "unrelated-$token.txt")

        val allFiles = listOf(
            staleThumb,
            stalePicked,
            stalePdf,
            freshThumb,
            freshPicked,
            freshPdf,
            unrelated,
        )
        for (file in allFiles) {
            file.writeBytes("temp".toByteArray(Charsets.UTF_8))
        }
        val staleModifiedMillis = System.currentTimeMillis() - 180_000L
        for (staleFile in listOf(staleThumb, stalePicked, stalePdf)) {
            assertTrue(staleFile.setLastModified(staleModifiedMillis))
        }

        store.lock()
        store.waitForPendingCleanup()

        assertFalse(staleThumb.exists())
        assertFalse(stalePicked.exists())
        assertFalse(stalePdf.exists())
        assertFalse(freshThumb.exists())
        assertFalse(freshPicked.exists())
        assertFalse(freshPdf.exists())
        assertTrue(unrelated.exists())
    }

    @Test
    fun lockIsIdempotentWhenAlreadyLocked() = runTest {
        assertFalse(store.isUnlocked.value)
        assertTrue(store.items.value.isEmpty())

        store.lock()
        assertFalse(store.isUnlocked.value)
        assertTrue(store.items.value.isEmpty())

        store.setupPinAndUnlock("2580")
        store.addEvidence(
            data = "vault-idempotency-bytes".toByteArray(Charsets.UTF_8),
            filename = "note.jpg",
            mimeType = "image/jpeg",
            who = "A",
            platform = "Zalo",
            occurredNote = "Test",
            isSensitiveUnder18 = false,
        )
        assertTrue(store.isUnlocked.value)
        assertEquals(1, store.items.value.size)

        store.lock()
        store.lock()
        assertFalse(store.isUnlocked.value)
        assertTrue(store.items.value.isEmpty())
    }

    @Test
    fun updateItemMetadataPersistsPreservesHashAndEnforcesLimits() = runTest {
        store.setupPinAndUnlock("3690")
        val payload = "immutable-evidence-bytes".toByteArray(Charsets.UTF_8)
        val addResult = store.addEvidence(
            data = payload,
            filename = "chat.jpg",
            mimeType = "image/jpeg",
            who = "Ban dau",
            platform = "Zalo",
            occurredNote = "Ghi chu cu",
            isSensitiveUnder18 = false,
        )

        val savedItem = (addResult as? AddEvidenceResult.Saved)?.item
            ?: throw AssertionError("Expected AddEvidenceResult.Saved")

        val oversizedWho = "A".repeat(EvidenceVaultStore.MAX_WHO_SCALARS + 20)
        val oversizedPlatform = "P".repeat(EvidenceVaultStore.MAX_PLATFORM_SCALARS + 15)
        val oversizedNote = "N".repeat(EvidenceVaultStore.MAX_OCCURRED_NOTE_SCALARS + 40)

        val updated = store.updateItemMetadata(
            id = savedItem.id,
            who = "  $oversizedWho  ",
            platform = " $oversizedPlatform ",
            occurredNote = " $oversizedNote ",
        )

        assertEquals(savedItem.id, updated.id)
        assertEquals(savedItem.sha256Hash, updated.sha256Hash)
        assertEquals(savedItem.encryptedRelPath, updated.encryptedRelPath)
        assertEquals(EvidenceVaultStore.MAX_WHO_SCALARS, CaseTextFormat.unicodeScalarCount(updated.who))
        assertEquals(
            EvidenceVaultStore.MAX_PLATFORM_SCALARS,
            CaseTextFormat.unicodeScalarCount(updated.platform),
        )
        assertEquals(
            EvidenceVaultStore.MAX_OCCURRED_NOTE_SCALARS,
            CaseTextFormat.unicodeScalarCount(updated.occurredNote),
        )

        val cleanUpdated = store.updateItemMetadata(
            id = savedItem.id,
            who = "  Nhóm lớp 9B  ",
            platform = "  Facebook  ",
            occurredNote = "  Chụp lúc 21h tối thứ Hai  ",
        )
        assertEquals("Nhóm lớp 9B", cleanUpdated.who)
        assertEquals("Facebook", cleanUpdated.platform)
        assertEquals("Chụp lúc 21h tối thứ Hai", cleanUpdated.occurredNote)

        try {
            store.updateItemMetadata(
                id = UUID.randomUUID().toString(),
                who = "X",
                platform = "Y",
                occurredNote = "Z",
            )
            fail("Expected NoSuchElementException for unknown vault item id")
        } catch (_: NoSuchElementException) {
        }

        store.lock()
        assertThrowsVaultError(VaultError.Locked) {
            store.updateItemMetadata(
                id = savedItem.id,
                who = "X",
                platform = "Y",
                occurredNote = "Z",
            )
        }

        assertEquals(VaultUnlockResult.Unlocked, store.unlockWithPin("3690"))
        val reloaded = store.items.value.firstOrNull { item -> item.id == savedItem.id }
            ?: throw AssertionError("Expected updated item after unlock")
        assertEquals("Nhóm lớp 9B", reloaded.who)
        assertEquals("Facebook", reloaded.platform)
        assertEquals("Chụp lúc 21h tối thứ Hai", reloaded.occurredNote)
        assertEquals(savedItem.sha256Hash, reloaded.sha256Hash)
        assertArrayEquals(payload, store.decryptedData(reloaded))
    }

    @Test
    fun temporaryVideoPlaybackFileDecryptsAndSweepsOnLock() = runTest {
        store.setupPinAndUnlock("1470")
        val imagePayload = "jpeg-image-bytes".toByteArray(Charsets.UTF_8)
        val videoPayload = "synthetic-mp4-stream-bytes".toByteArray(Charsets.UTF_8)

        val imageResult = store.addEvidence(
            data = imagePayload,
            filename = "still.jpg",
            mimeType = "image/jpeg",
            who = "A",
            platform = "Zalo",
            occurredNote = "",
            isSensitiveUnder18 = false,
        )
        val videoResult = store.addEvidence(
            data = videoPayload,
            filename = "recording.mp4",
            mimeType = "video/mp4",
            who = "B",
            platform = "TikTok",
            occurredNote = "Quay màn hình",
            isSensitiveUnder18 = false,
        )

        val imageItem = (imageResult as? AddEvidenceResult.Saved)?.item
            ?: throw AssertionError("Expected saved image item")
        val videoItem = (videoResult as? AddEvidenceResult.Saved)?.item
            ?: throw AssertionError("Expected saved video item")

        assertThrowsVaultError(VaultError.UnsupportedMedia) {
            store.temporaryVideoPlaybackFile(imageItem)
        }

        val playbackFile = store.temporaryVideoPlaybackFile(videoItem)
        assertTrue(playbackFile.name.startsWith("keben-vplay-"))
        assertEquals("mp4", playbackFile.extension)
        assertArrayEquals(videoPayload, playbackFile.readBytes())

        store.lock()
        store.waitForPendingCleanup()
        assertFalse(playbackFile.exists())

        assertThrowsVaultError(VaultError.Locked) {
            store.temporaryVideoPlaybackFile(videoItem)
        }
    }

    @Test
    fun pinLockoutTriggersAfterFiveFailuresAndResetsOnExpiryAndBiometrics() = runTest {
        val currentWallMillis = AtomicLong(1_700_000_000_000L)
        val currentMonotonicMillis = AtomicLong(5_000_000L)
        fun advanceClocks(deltaSeconds: Long) {
            val deltaMillis = deltaSeconds * 1_000L
            currentWallMillis.addAndGet(deltaMillis)
            currentMonotonicMillis.addAndGet(deltaMillis)
        }

        val customStore = InMemorySecureKeyValueStore()
        val throttledStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = customStore,
            biometricsAvailable = { true },
            wallClockMillis = { currentWallMillis.get() },
            monotonicClockMillis = { currentMonotonicMillis.get() },
        )

        assertEquals(
            VaultUnlockResult.Unlocked,
            throttledStore.unlockWithBiometrics { BiometricOutcome.SUCCESS },
        )
        throttledStore.setPin("2468")
        throttledStore.lock()

        for (attempt in 1 until EvidenceVaultStore.MAX_PIN_FAILURES_BEFORE_LOCKOUT) {
            assertEquals(
                "Wrong attempt $attempt must fail with InvalidPin",
                VaultUnlockResult.InvalidPin,
                throttledStore.unlockWithPin("0000"),
            )
            assertEquals(0, throttledStore.pinLockoutRemainingSeconds.value)
        }

        val fifthOutcome = throttledStore.unlockWithPin("0000")
        assertTrue(fifthOutcome is VaultUnlockResult.LockedOut)
        assertTrue(throttledStore.pinLockoutRemainingSeconds.value > 0)

        val blockedCorrect = throttledStore.unlockWithPin("2468")
        assertTrue(blockedCorrect is VaultUnlockResult.LockedOut)
        assertFalse(throttledStore.isUnlocked.value)

        advanceClocks(31L)
        assertEquals(0, throttledStore.pinLockoutRemainingSeconds.value)
        assertEquals(VaultUnlockResult.Unlocked, throttledStore.unlockWithPin("2468"))
        assertTrue(throttledStore.isUnlocked.value)
        throttledStore.lock()

        repeat(EvidenceVaultStore.MAX_PIN_FAILURES_BEFORE_LOCKOUT) {
            assertNotEquals(VaultUnlockResult.Unlocked, throttledStore.unlockWithPin("9999"))
        }
        assertTrue(throttledStore.pinLockoutRemainingSeconds.value > 0)

        assertEquals(
            VaultUnlockResult.Unlocked,
            throttledStore.unlockWithBiometrics { BiometricOutcome.SUCCESS },
        )
        assertTrue(throttledStore.pinLockoutRemainingSeconds.value > 0)
        assertEquals(
            BiometricManager.Authenticators.BIOMETRIC_STRONG,
            AndroidBiometricAuthenticator.ALLOWED_AUTHENTICATORS,
        )
    }

    @Test
    fun sanitizesUnsafeVideoExtensionFilenameAndRejectsPathTraversal() = runTest {
        store.setupPinAndUnlock("4321")

        assertEquals("mov", EvidenceVaultStore.sanitizedVideoExtension("MOV"))
        assertEquals("mp4", EvidenceVaultStore.sanitizedVideoExtension("../sh"))
        assertEquals("mp4", EvidenceVaultStore.sanitizedVideoExtension("html"))

        val videoPayload = byteArrayOf(0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70)
        val result = store.addEvidence(
            data = videoPayload,
            filename = "../../evil\\clip\n.html",
            mimeType = "video/mp4",
            who = "",
            platform = "",
            occurredNote = "",
            isSensitiveUnder18 = false,
        )
        val savedItem = (result as? AddEvidenceResult.Saved)?.item
            ?: throw AssertionError("Expected saved video item")
        assertFalse(savedItem.filename.contains(".."))
        assertFalse(savedItem.filename.contains("/"))
        assertFalse(savedItem.filename.contains("\\"))
        assertFalse(savedItem.filename.contains("\n"))

        val playbackFile = store.temporaryVideoPlaybackFile(savedItem)
        assertEquals("mp4", playbackFile.extension)

        for (unsafePath in listOf("", "/etc/passwd", "../secret.enc", "items\\..\\escape.enc")) {
            try {
                store.resolvedFile(unsafePath)
                fail("Expected IllegalArgumentException for unsafe relative path: $unsafePath")
            } catch (_: IllegalArgumentException) {
            }
        }
    }

    @Test
    fun userScopeIsolatesVaultAndSharedPasscodeIsIndependentFromVaultPin() = runTest {
        val sharedKeyStore = InMemorySecureKeyValueStore()
        val scopedBaseDir = File(sandboxRoot, "scoped")

        val storeAlice = EvidenceVaultStore(
            rootDir = scopedBaseDir,
            tempDir = tempDir,
            secureStore = sharedKeyStore,
            userScope = "usr_alice",
            biometricsAvailable = { false },
        )
        val storeBob = EvidenceVaultStore(
            rootDir = scopedBaseDir,
            tempDir = tempDir,
            secureStore = sharedKeyStore,
            userScope = "usr_bob",
            biometricsAvailable = { false },
        )

        assertNotEquals(storeAlice.storageDir, storeBob.storageDir)
        assertTrue(storeAlice.matchesUserScope("usr_alice"))
        assertFalse(storeAlice.matchesUserScope("usr_bob"))

        storeAlice.setupPinAndUnlock("123456")
        assertTrue(storeAlice.hasPin.value)
        assertFalse(storeAlice.hasSharedPasscode.value)
        assertFalse(storeBob.hasPin.value)

        storeAlice.addEvidence(
            data = "alice-private-evidence".toByteArray(Charsets.UTF_8),
            filename = "alice.jpg",
            mimeType = "image/jpeg",
            isSensitiveUnder18 = false,
        )
        assertEquals(1, storeAlice.items.value.size)

        storeBob.setupPinAndUnlock("654321")
        assertTrue(storeBob.isUnlocked.value)
        assertTrue(storeBob.items.value.isEmpty())

        storeAlice.syncSharedPasscode("2468")
        assertTrue(storeAlice.hasSharedPasscode.value)
        assertFalse(storeBob.hasSharedPasscode.value)
        assertTrue(storeAlice.verifySharedPasscode("2468"))
        assertFalse(storeBob.verifySharedPasscode("2468"))

        storeAlice.lock()
        assertEquals(VaultUnlockResult.InvalidPin, storeAlice.unlockWithPin("2468"))
        assertEquals(VaultUnlockResult.Unlocked, storeAlice.unlockWithPin("123456"))

        storeAlice.clearSharedPasscode()
        assertFalse(storeAlice.hasSharedPasscode.value)
        assertFalse(storeAlice.verifySharedPasscode("2468"))
    }

    @Test
    fun exportPackagePdfUsesUniqueFilenamesAndRejectsWhenLocked() = runTest {
        store.setupPinAndUnlock("7777")
        val pngHeader = byteArrayOf(
            0x89.toByte(), 0x50, 0x4E, 0x47,
            0x0D, 0x0A, 0x1A, 0x0A,
        )
        val addResult = store.addEvidence(
            data = pngHeader,
            filename = "sample.png",
            mimeType = "image/png",
            who = "A",
            platform = "Zalo",
            occurredNote = "Test",
            isSensitiveUnder18 = false,
        )
        val savedItem = (addResult as? AddEvidenceResult.Saved)?.item
            ?: throw AssertionError("Expected saved item")

        val firstFile = store.writeShareablePdfFile(listOf(savedItem))
        val secondFile = store.writeShareablePdfFile(listOf(savedItem))
        assertNotEquals(firstFile.name, secondFile.name)

        store.lock()
        assertThrowsVaultError(VaultError.Locked) {
            store.writeShareablePdfFile(listOf(savedItem))
        }
        assertThrowsVaultError(VaultError.Locked) {
            store.exportPackagePdfData(listOf(savedItem))
        }
    }

    @Test
    fun concurrentPinVerificationSerializesLockout() = runTest {
        store.setupPinAndUnlock("2468")
        store.lock()

        val wrongResults = coroutineScope {
            (0 until (EvidenceVaultStore.MAX_PIN_FAILURES_BEFORE_LOCKOUT + 1)).map {
                async(Dispatchers.Default) {
                    store.verifyPin("0000")
                }
            }.awaitAll()
        }

        assertTrue(wrongResults.all { matched -> !matched })
        assertTrue(store.pinLockoutRemainingSeconds.value > 0)
        assertFalse(store.verifyPin("2468"))
    }

    @Test
    fun deleteItemEvictsArbitraryCachedThumbnailSizes() = runTest {
        store.setupPinAndUnlock("2468")
        val pngBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
        val pngBytes = Base64.getDecoder().decode(pngBase64)
        val addResult = store.addEvidence(
            data = pngBytes,
            filename = "pixel.png",
            mimeType = "image/png",
            who = "A",
            platform = "Zalo",
            occurredNote = "",
            isSensitiveUnder18 = false,
        )
        val savedItem = (addResult as? AddEvidenceResult.Saved)?.item
            ?: throw AssertionError("Expected saved item")

        val loaded = store.loadThumbnailBytes(savedItem, maxDimension = 300)
        assertNotNull(loaded)
        assertNotNull(store.cachedThumbnailBytes(savedItem.id, maxDimension = 300))

        store.deleteItem(savedItem)
        assertNull(store.cachedThumbnailBytes(savedItem.id, maxDimension = 300))
        assertNull(store.cachedBlurredThumbnailBytes(savedItem.id, maxDimension = 300))
        assertTrue(store.items.value.isEmpty())
    }

    @Test
    fun existingVaultRejectsUnauthenticatedPinSetupWhenBiometricsUnavailable() = runTest {
        val biometricStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { true },
        )
        assertEquals(
            VaultUnlockResult.Unlocked,
            biometricStore.unlockWithBiometrics { BiometricOutcome.SUCCESS },
        )
        biometricStore.addEvidence(
            data = "protected-evidence".toByteArray(Charsets.UTF_8),
            filename = "secret.jpg",
            mimeType = "image/jpeg",
            who = "A",
            platform = "Zalo",
            occurredNote = "Test",
            isSensitiveUnder18 = false,
        )
        biometricStore.lock()

        val lockedOutStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
        )
        assertTrue(lockedOutStore.hasExistingVaultData.value)
        assertFalse(lockedOutStore.hasPin.value)
        assertFalse(lockedOutStore.isUnlocked.value)

        assertThrowsVaultError(VaultError.ExistingDataRequiresAuth) {
            lockedOutStore.setupPinAndUnlock("1234")
        }
        assertThrowsVaultError(VaultError.ExistingDataRequiresAuth) {
            lockedOutStore.setPin("1234")
        }
        assertThrowsVaultError(VaultError.ExistingDataRequiresAuth) {
            lockedOutStore.configurePinFromSettings(currentPin = null, newPin = "1234")
        }
        assertFalse(lockedOutStore.hasPin.value)
        assertFalse(lockedOutStore.isUnlocked.value)

        val manifestOnlyStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = InMemorySecureKeyValueStore(),
            biometricsAvailable = { false },
        )
        assertTrue(manifestOnlyStore.hasExistingVaultData.value)
        assertThrowsVaultError(VaultError.ExistingDataRequiresAuth) {
            manifestOnlyStore.setupPinAndUnlock("5678")
        }
        assertFalse(manifestOnlyStore.isUnlocked.value)

        val itemsOnlyRoot = File(sandboxRoot, "items-only")
        val itemsOnlyDir = File(itemsOnlyRoot, "items")
        assertTrue(itemsOnlyDir.mkdirs())
        File(itemsOnlyDir, "${UUID.randomUUID()}.enc").writeBytes("encrypted-blob".toByteArray(Charsets.UTF_8))
        val itemsOnlyStore = EvidenceVaultStore(
            rootDir = itemsOnlyRoot,
            tempDir = tempDir,
            secureStore = InMemorySecureKeyValueStore(),
            biometricsAvailable = { false },
        )
        assertTrue(itemsOnlyStore.hasExistingVaultData.value)
        assertThrowsVaultError(VaultError.ExistingDataRequiresAuth) {
            itemsOnlyStore.setupPinAndUnlock("5678")
        }
        assertFalse(itemsOnlyStore.isUnlocked.value)

        val reinstallRoot = File(sandboxRoot, "reinstall-empty")
        val reinstalledStore = EvidenceVaultStore(
            rootDir = reinstallRoot,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
        )
        assertFalse(reinstalledStore.hasExistingVaultData.value)
        assertFalse(reinstalledStore.hasPin.value)
        reinstalledStore.setupPinAndUnlock("2468")
        assertTrue(reinstalledStore.hasPin.value)
        assertTrue(reinstalledStore.isUnlocked.value)
    }

    @Test
    fun unlockRespectsConcurrentLockAndDistinguishesCorruptedDataFromInvalidPin() = runTest {
        val raceStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { true },
        )

        val raceOutcome = raceStore.unlockWithBiometrics {
            raceStore.lock()
            BiometricOutcome.SUCCESS
        }
        assertEquals(VaultUnlockResult.Failed, raceOutcome)
        assertFalse(raceStore.isUnlocked.value)

        store.setupPinAndUnlock("2468")
        store.addEvidence(
            data = "evidence-data".toByteArray(Charsets.UTF_8),
            filename = "img.jpg",
            mimeType = "image/jpeg",
            who = "",
            platform = "",
            occurredNote = "",
            isSensitiveUnder18 = false,
        )
        store.lock()

        assertEquals(VaultUnlockResult.InvalidPin, store.unlockWithPin("0000"))

        val manifestFile = File(vaultRootDir, "manifest.enc")
        manifestFile.writeBytes("corrupted-ciphertext".toByteArray(Charsets.UTF_8))

        val corruptedOutcome = store.unlockWithPin("2468")
        assertEquals(VaultUnlockResult.CorruptedData, corruptedOutcome)
        assertFalse(store.isUnlocked.value)

        val removalKeyStore = InMemorySecureKeyValueStore()
        val removalStore = EvidenceVaultStore(
            rootDir = File(sandboxRoot, "removal-check"),
            tempDir = tempDir,
            secureStore = removalKeyStore,
            biometricsAvailable = { true },
        )
        assertEquals(
            VaultUnlockResult.Unlocked,
            removalStore.unlockWithBiometrics { BiometricOutcome.SUCCESS },
        )
        removalStore.setPin("2468")
        removalKeyStore.saveItem(
            data = "not-valid-json".toByteArray(Charsets.UTF_8),
            service = EvidenceVaultStore.KEYSTORE_SERVICE,
            account = EvidenceVaultStore.PIN_ACCOUNT_PREFIX,
        )
        assertThrowsVaultError(VaultError.CorruptedData) {
            removalStore.verifyPinForRemoval("2468")
        }
        assertEquals(VaultUnlockResult.CorruptedData, removalStore.unlockWithPin("2468"))
    }

    @Test
    fun deferredInitialProbeSurvivesBiometricsRefreshBeforeHydration() = runTest {
        val probeRoot = File(sandboxRoot, "probe-scope")
        val seedStore = EvidenceVaultStore(
            rootDir = probeRoot,
            tempDir = tempDir,
            secureStore = secureStore,
            userScope = "usr_probe",
            biometricsAvailable = { false },
        )
        seedStore.setupPinAndUnlock("2468")
        seedStore.syncSharedPasscode("1357")
        seedStore.lock()

        val deferredStore = EvidenceVaultStore(
            rootDir = probeRoot,
            tempDir = tempDir,
            secureStore = secureStore,
            userScope = "usr_probe",
            biometricsAvailable = { false },
            deferInitialProbe = true,
        )
        assertFalse(deferredStore.hasPin.value)
        assertFalse(deferredStore.hasSharedPasscode.value)

        deferredStore.refreshBiometricsState()
        deferredStore.refreshBiometricsStateAsync()
        deferredStore.hydrateInitialStateIfNeeded()

        assertTrue(deferredStore.hasPin.value)
        assertTrue(deferredStore.hasSharedPasscode.value)
    }

    @Test
    fun monotonicLockoutResistsWallClockManipulationAndDecodesLegacyRecord() = runTest {
        val currentWallMillis = AtomicLong(1_700_000_000_000L)
        val currentMonotonicMillis = AtomicLong(10_000_000L)
        fun setClocks(wallEpochSeconds: Long, monotonicSeconds: Long) {
            currentWallMillis.set(wallEpochSeconds * 1_000L)
            currentMonotonicMillis.set(monotonicSeconds * 1_000L)
        }

        val customKeyStore = InMemorySecureKeyValueStore()
        val monotonicStore = EvidenceVaultStore(
            rootDir = File(sandboxRoot, "monotonic"),
            tempDir = tempDir,
            secureStore = customKeyStore,
            biometricsAvailable = { false },
            wallClockMillis = { currentWallMillis.get() },
            monotonicClockMillis = { currentMonotonicMillis.get() },
        )
        monotonicStore.setupPinAndUnlock("2468")
        monotonicStore.syncSharedPasscode("1357")
        monotonicStore.lock()

        repeat(EvidenceVaultStore.MAX_PIN_FAILURES_BEFORE_LOCKOUT) {
            assertNotEquals(VaultUnlockResult.Unlocked, monotonicStore.unlockWithPin("0000"))
        }
        assertEquals(30, monotonicStore.pinLockoutRemainingSeconds.value)

        setClocks(wallEpochSeconds = 1_700_007_205L, monotonicSeconds = 10_005L)
        assertEquals(25, monotonicStore.pinLockoutRemainingSeconds.value)
        assertEquals(VaultUnlockResult.LockedOut(25), monotonicStore.unlockWithPin("2468"))

        setClocks(wallEpochSeconds = 1_699_913_600L, monotonicSeconds = 10_005L)
        assertEquals(25, monotonicStore.pinLockoutRemainingSeconds.value)
        assertTrue(monotonicStore.pinLockoutRemainingSeconds.value <= EvidenceVaultStore.MAX_LOCKOUT_SECONDS)

        setClocks(wallEpochSeconds = 1_699_913_631L, monotonicSeconds = 10_031L)
        assertEquals(0, monotonicStore.pinLockoutRemainingSeconds.value)
        assertEquals(VaultUnlockResult.Unlocked, monotonicStore.unlockWithPin("2468"))
        monotonicStore.lock()

        setClocks(wallEpochSeconds = 1_700_000_000L, monotonicSeconds = 10_000L)
        repeat(EvidenceVaultStore.MAX_PIN_FAILURES_BEFORE_LOCKOUT) {
            assertNotEquals(VaultUnlockResult.Unlocked, monotonicStore.unlockWithPin("9999"))
        }

        setClocks(wallEpochSeconds = 1_700_000_010L, monotonicSeconds = 5L)
        assertEquals(20, monotonicStore.pinLockoutRemainingSeconds.value)

        setClocks(wallEpochSeconds = 1_699_900_000L, monotonicSeconds = 5L)
        assertEquals(30, monotonicStore.pinLockoutRemainingSeconds.value)

        val legacyThrottleJson = "{\"failedAttempts\":8,\"lockedUntil\":\"2023-11-15T00:00:00Z\"}"
            .toByteArray(Charsets.UTF_8)
        customKeyStore.saveItem(
            data = legacyThrottleJson,
            service = EvidenceVaultStore.KEYSTORE_SERVICE,
            account = EvidenceVaultStore.PIN_THROTTLE_ACCOUNT_PREFIX,
        )
        setClocks(wallEpochSeconds = 1_699_900_000L, monotonicSeconds = 50L)
        assertEquals(
            EvidenceVaultStore.MAX_LOCKOUT_SECONDS,
            monotonicStore.pinLockoutRemainingSeconds.value,
        )

        setClocks(wallEpochSeconds = 1_700_000_000L, monotonicSeconds = 20_000L)
        repeat(EvidenceVaultStore.MAX_PIN_FAILURES_BEFORE_LOCKOUT) {
            assertFalse(monotonicStore.verifySharedPasscode("0000"))
        }
        assertEquals(30, monotonicStore.sharedPasscodeLockoutRemainingSeconds.value)

        setClocks(wallEpochSeconds = 1_700_003_602L, monotonicSeconds = 20_002L)
        assertEquals(28, monotonicStore.sharedPasscodeLockoutRemainingSeconds.value)
        assertFalse(monotonicStore.verifySharedPasscode("1357"))

        setClocks(wallEpochSeconds = 1_700_003_631L, monotonicSeconds = 20_031L)
        assertEquals(0, monotonicStore.sharedPasscodeLockoutRemainingSeconds.value)
        assertTrue(monotonicStore.verifySharedPasscode("1357"))
    }

    @Test
    fun aesGcmStreamingSealAndOpenRoundTripAndDeletesStagingFileOnBadTag() {
        val cryptoDir = File(sandboxRoot, "aes-stream")
        val encryptionKey = AesGcmCrypto.generateRandomKey()
        val multiChunkSize = AesGcmCrypto.STREAM_BUFFER_SIZE_BYTES * 2 + 137
        val plaintext = ByteArray(multiChunkSize) { index -> ((index * 31 + 17) and 0xFF).toByte() }
        val expectedSha256 = AesGcmCrypto.sha256Hex(plaintext)

        val encryptedFile = File(cryptoDir, "payload.enc")
        val sealResult = AesGcmCrypto.sealToFile(
            input = ByteArrayInputStream(plaintext),
            key = encryptionKey,
            destination = encryptedFile,
            syncToDisk = false,
        )

        assertEquals(plaintext.size.toLong(), sealResult.byteCount)
        assertEquals(expectedSha256, sealResult.sha256Hex)
        assertTrue(encryptedFile.exists())
        val expectedChunkCount =
            (plaintext.size + AesGcmCrypto.CHUNKED_AEAD_CHUNK_SIZE_BYTES - 1) /
                AesGcmCrypto.CHUNKED_AEAD_CHUNK_SIZE_BYTES
        assertEquals(
            AesGcmCrypto.CHUNKED_AEAD_HEADER_SIZE_BYTES.toLong() +
                plaintext.size.toLong() +
                expectedChunkCount.toLong() * AesGcmCrypto.TAG_SIZE_BYTES.toLong(),
            encryptedFile.length(),
        )
        assertArrayEquals(plaintext, AesGcmCrypto.open(encryptedFile.readBytes(), encryptionKey))

        val legacyV1File = File(cryptoDir, "legacy-v1.enc")
        legacyV1File.writeBytes(AesGcmCrypto.seal(plaintext, encryptionKey))
        val legacyDecryptedFile = File(cryptoDir, "legacy-v1.dec")
        AesGcmCrypto.openToFile(
            source = legacyV1File,
            key = encryptionKey,
            destination = legacyDecryptedFile,
            syncToDisk = false,
        )
        assertArrayEquals(plaintext, legacyDecryptedFile.readBytes())
        assertArrayEquals(plaintext, AesGcmCrypto.open(legacyV1File.readBytes(), encryptionKey))

        val emptyFile = File(cryptoDir, "empty.enc")
        val emptySeal = AesGcmCrypto.sealToFile(
            input = ByteArrayInputStream(ByteArray(0)),
            key = encryptionKey,
            destination = emptyFile,
            syncToDisk = false,
        )
        assertEquals(0L, emptySeal.byteCount)
        assertArrayEquals(ByteArray(0), AesGcmCrypto.open(emptyFile.readBytes(), encryptionKey))
        val emptyDecFile = File(cryptoDir, "empty.dec")
        AesGcmCrypto.openToFile(emptyFile, encryptionKey, emptyDecFile, syncToDisk = false)
        assertEquals(0L, emptyDecFile.length())

        val exactChunkPlaintext = ByteArray(AesGcmCrypto.CHUNKED_AEAD_CHUNK_SIZE_BYTES) { index ->
            (index and 0xFF).toByte()
        }
        val exactChunkFile = File(cryptoDir, "exact-chunk.enc")
        AesGcmCrypto.sealToFile(
            input = ByteArrayInputStream(exactChunkPlaintext),
            key = encryptionKey,
            destination = exactChunkFile,
            syncToDisk = false,
        )
        assertArrayEquals(exactChunkPlaintext, AesGcmCrypto.open(exactChunkFile.readBytes(), encryptionKey))
        assertTrue(
            cryptoDir.listFiles().orEmpty().none { file -> file.name.endsWith(".tmp") },
        )

        val decryptedFile = File(cryptoDir, "payload.dec")
        AesGcmCrypto.openToFile(
            source = encryptedFile,
            key = encryptionKey,
            destination = decryptedFile,
            syncToDisk = false,
        )
        assertTrue(decryptedFile.exists())
        assertArrayEquals(plaintext, decryptedFile.readBytes())
        assertTrue(
            cryptoDir.listFiles().orEmpty().none { file -> file.name.endsWith(".tmp") },
        )

        val corruptedBytes = encryptedFile.readBytes()
        corruptedBytes[corruptedBytes.lastIndex] =
            (corruptedBytes[corruptedBytes.lastIndex].toInt() xor 0xFF).toByte()
        val corruptedFile = File(cryptoDir, "payload-corrupted.enc")
        corruptedFile.writeBytes(corruptedBytes)

        val corruptionOutputDir = File(sandboxRoot, "aes-corrupted-out")
        val corruptedDestination = File(corruptionOutputDir, "should-not-exist.bin")
        try {
            AesGcmCrypto.openToFile(
                source = corruptedFile,
                key = encryptionKey,
                destination = corruptedDestination,
                syncToDisk = false,
            )
            fail("Expected KeystoreCorruptionException on tampered AES-GCM tag")
        } catch (error: KeystoreCorruptionException) {
            assertTrue(
                "Expected AEADBadTagException cause, got ${error.cause}",
                error.cause is AEADBadTagException,
            )
        }

        assertFalse(corruptedDestination.exists())
        assertTrue(
            corruptionOutputDir.listFiles().orEmpty().isEmpty(),
        )
    }

    @Test
    fun vaultPdfExporterStreamsValidPdfDirectlyToOutputStream() {
        val exporter = VaultPdfExporter(context = null)
        val exportInstant = Instant.parse("2026-12-16T08:30:00Z")
        val imageItem = VaultItem(
            id = "item-stream-1",
            createdAtIso = "2026-12-16T08:15:00Z",
            sha256Hash = "a".repeat(64),
            mimeType = "image/png",
            filename = "bang-chung.png",
            encryptedRelPath = "items/item-stream-1.enc",
            who = "Bạn A",
            platform = "Zalo",
            occurredNote = "Ảnh chụp màn hình",
        )
        val videoItem = VaultItem(
            id = "item-stream-2",
            createdAtIso = "2026-12-16T08:20:00Z",
            sha256Hash = "b".repeat(64),
            mimeType = "video/mp4",
            filename = "quay-man-hinh.mp4",
            encryptedRelPath = "items/item-stream-2.enc",
            who = "Bạn B",
            platform = "TikTok",
            occurredNote = "Đoạn video ngắn",
        )

        val requestedItemIds = mutableListOf<String>()
        val rawOutput = ByteArrayOutputStream()
        var flushCount = 0
        val trackingStream = object : FilterOutputStream(rawOutput) {
            override fun write(buffer: ByteArray, offset: Int, length: Int) {
                out.write(buffer, offset, length)
            }

            override fun flush() {
                flushCount += 1
                super.flush()
            }
        }

        exporter.exportPdfToStream(
            items = listOf(imageItem, videoItem),
            exportInstant = exportInstant,
            imageProvider = { item ->
                requestedItemIds.add(item.id)
                byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47)
            },
            outputStream = trackingStream,
        )

        val streamedBytes = rawOutput.toByteArray()
        val pdfPrefix = "%PDF-".toByteArray(Charsets.US_ASCII)
        val pdfText = streamedBytes.toString(Charsets.US_ASCII)
        assertTrue(startsWithBytes(streamedBytes, pdfPrefix))
        assertTrue(pdfText.contains("%%EOF"))
        assertTrue(pdfText.contains(imageItem.sha256Hash))
        assertTrue(pdfText.contains(videoItem.sha256Hash))
        assertTrue(pdfText.contains("GOI BANG CHUNG KE BEN"))
        assertTrue(pdfText.contains("Anh chup man hinh"))
        assertTrue(pdfText.contains("Doan video ngan"))
        assertTrue(streamedBytes.all { byte -> (byte.toInt() and 0x80) == 0 })
        assertTrue(flushCount >= 1)
        assertEquals(listOf(imageItem.id, videoItem.id), requestedItemIds)
        assertEquals("Duong di da duoc dong bo - 100%", VaultPdfExporter.foldVietnameseToAscii("Đường đi đã được đồng bộ · 100%"))

        try {
            exporter.exportPdfToStream(
                items = emptyList(),
                exportInstant = exportInstant,
                imageProvider = { null },
                outputStream = ByteArrayOutputStream(),
            )
            fail("Expected IllegalArgumentException for empty vault item list")
        } catch (_: IllegalArgumentException) {
        }
    }

    @Test
    fun deferredInitialProbeAndLockedKeystorePreventPinOverwrite() = runTest {
        store.setupPinAndUnlock("2468")
        store.lock()

        val deferredStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
            deferInitialProbe = true,
        )
        assertFalse(deferredStore.hasPin.value)

        assertThrowsVaultError(VaultError.Locked) {
            deferredStore.setupPinAndUnlock("9999")
        }
        assertTrue(deferredStore.hasPin.value)
        assertThrowsVaultError(VaultError.Locked) {
            deferredStore.setPin("9999")
        }
        assertThrowsVaultError(VaultError.InvalidCurrentPin) {
            deferredStore.configurePinFromSettings(currentPin = null, newPin = "9999")
        }
        assertEquals(VaultUnlockResult.InvalidPin, deferredStore.unlockWithPin("9999"))
        assertEquals(VaultUnlockResult.Unlocked, deferredStore.unlockWithPin("2468"))

        var keystoreLocked = true
        val transientLockedStore = object : SecureKeyValueStore {
            override fun loadItem(service: String, account: String): ByteArray? {
                if (keystoreLocked) {
                    throw KeystoreLockedException("locked")
                }
                return secureStore.loadItem(service, account)
            }

            override fun saveItem(data: ByteArray, service: String, account: String) {
                if (keystoreLocked) {
                    throw KeystoreLockedException("locked")
                }
                secureStore.saveItem(data, service, account)
            }

            override fun deleteItem(service: String, account: String) {
                if (keystoreLocked) {
                    throw KeystoreLockedException("locked")
                }
                secureStore.deleteItem(service, account)
            }
        }
        val lockedHydrationStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = transientLockedStore,
            biometricsAvailable = { false },
            deferInitialProbe = true,
        )
        lockedHydrationStore.hydrateInitialStateIfNeeded()
        assertFalse(lockedHydrationStore.hasPin.value)

        keystoreLocked = false
        assertThrowsVaultError(VaultError.Locked) {
            lockedHydrationStore.setupPinAndUnlock("1111")
        }
        assertTrue(lockedHydrationStore.hasPin.value)
        assertEquals(VaultUnlockResult.Unlocked, lockedHydrationStore.unlockWithPin("2468"))
    }

    @Test
    fun temporaryVideoPlaybackUsesPrivateTempDirNotShareDirAndLockPurgesBoth() = runTest {
        val privateTempDir = File(sandboxRoot, "vault_temp")
        val exportedShareDir = File(sandboxRoot, "vault_share")
        val separatedStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = privateTempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
            shareDir = exportedShareDir,
        )
        separatedStore.setupPinAndUnlock("4321")
        val videoResult = separatedStore.addEvidence(
            data = "synthetic-mp4-video-content".toByteArray(Charsets.UTF_8),
            filename = "clip.mp4",
            mimeType = "video/mp4",
            who = "Bạn A",
            platform = "Zalo",
            occurredNote = "Video minh chứng",
            isSensitiveUnder18 = false,
        )
        val videoItem = (videoResult as AddEvidenceResult.Saved).item

        val playbackFile = separatedStore.temporaryVideoPlaybackFile(videoItem)
        assertTrue(playbackFile.exists())
        assertEquals(privateTempDir.canonicalFile, playbackFile.parentFile?.canonicalFile)
        assertTrue(exportedShareDir.listFiles()?.toList().orEmpty().isEmpty())

        exportedShareDir.mkdirs()
        val staleSharedPdf = File(exportedShareDir, "KeBen-BangChung-20261216-000000-abcd1234.pdf")
        staleSharedPdf.writeText("%PDF-1.4")
        assertTrue(staleSharedPdf.exists())

        separatedStore.lock()
        separatedStore.waitForPendingCleanup()
        assertFalse(playbackFile.exists())
        assertFalse(staleSharedPdf.exists())
    }

    @Test
    fun deleteTemporaryFileAsyncAndMidOperationCancellationOrLockLeaveNoPlaintextArtifacts() = runBlocking {
        val isolatedTempDir = File(sandboxRoot, "vault_cancel_temp")
        val isolatedRootDir = File(sandboxRoot, "vault_cancel_root")
        val isolatedSecureStore = InMemorySecureKeyValueStore()
        var pdfImageHook: (() -> Unit)? = null
        val hookImageProcessor = object : VaultImageProcessor {
            override fun downscaleToJpeg(imageData: ByteArray, maxDimension: Int, quality: Int): ByteArray? = null

            override fun blurToJpeg(
                imageData: ByteArray,
                maxDimension: Int,
                blurRadius: Int,
                quality: Int,
            ): ByteArray? = null

            override fun extractVideoPosterJpeg(
                videoFile: File,
                maxDimension: Int,
                quality: Int,
            ): ByteArray? = null

            override fun transcodeToJpeg(imageData: ByteArray, maxBytes: Int): ByteArray? = null

            override fun preparePdfJpeg(
                imageData: ByteArray,
                mimeType: String,
                maxDimension: Int,
                quality: Int,
            ): ByteArray? {
                pdfImageHook?.invoke()
                return byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47)
            }
        }
        val racingStore = EvidenceVaultStore(
            rootDir = isolatedRootDir,
            tempDir = isolatedTempDir,
            secureStore = isolatedSecureStore,
            biometricsAvailable = { false },
            imageProcessor = hookImageProcessor,
        )
        racingStore.setupPinAndUnlock("5678")

        val imageSaved = racingStore.addEvidence(
            data = byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A),
            filename = "evidence.png",
            mimeType = "image/png",
            who = "Bạn A",
            platform = "Zalo",
            occurredNote = "Bằng chứng",
            isSensitiveUnder18 = false,
        ) as AddEvidenceResult.Saved

        val videoSaved = racingStore.addEvidence(
            data = ByteArray(1024 * 64) { index -> (index and 0xFF).toByte() },
            filename = "evidence.mp4",
            mimeType = "video/mp4",
            who = "Bạn B",
            platform = "TikTok",
            occurredNote = "Video",
            isSensitiveUnder18 = false,
        ) as AddEvidenceResult.Saved

        isolatedTempDir.mkdirs()
        val orphanedTemp = File(isolatedTempDir, "keben-vplay-orphan.mp4")
        orphanedTemp.writeText("plaintext-video")
        assertTrue(orphanedTemp.exists())
        racingStore.deleteTemporaryFileAsync(orphanedTemp)
        racingStore.waitForPendingCleanup()
        assertFalse(orphanedTemp.exists())

        val exportEntered = CountDownLatch(1)
        val allowExportContinue = CountDownLatch(1)
        pdfImageHook = {
            exportEntered.countDown()
            allowExportContinue.await(3, TimeUnit.SECONDS)
        }
        val cancelledPdfJob = launch(Dispatchers.Default, start = CoroutineStart.DEFAULT) {
            racingStore.writeShareablePdfFile(listOf(imageSaved.item))
        }
        assertTrue(exportEntered.await(3, TimeUnit.SECONDS))
        cancelledPdfJob.cancel()
        allowExportContinue.countDown()
        cancelledPdfJob.join()
        assertTrue(cancelledPdfJob.isCancelled)
        assertTrue(isolatedTempDir.listFiles().orEmpty().isEmpty())

        pdfImageHook = {
            racingStore.lock()
        }
        assertThrowsVaultError(VaultError.Locked) {
            racingStore.writeShareablePdfFile(listOf(imageSaved.item))
        }
        racingStore.waitForPendingCleanup()
        assertTrue(isolatedTempDir.listFiles().orEmpty().isEmpty())

        assertEquals(VaultUnlockResult.Unlocked, racingStore.unlockWithPin("5678"))
        val videoJob = Job()
        val callerDispatches = AtomicInteger(0)
        val sawPlaintextVideoBeforeCancel = AtomicBoolean(false)
        val cancelOnResumeDispatcher = object : CoroutineDispatcher() {
            override fun dispatch(context: CoroutineContext, block: Runnable) {
                val dispatchNumber = callerDispatches.incrementAndGet()
                if (dispatchNumber == 2) {
                    val existingVideoTemps = isolatedTempDir.listFiles().orEmpty().filter { file ->
                        file.name.startsWith("keben-vplay-")
                    }
                    sawPlaintextVideoBeforeCancel.set(existingVideoTemps.isNotEmpty())
                    videoJob.cancel()
                }
                Dispatchers.Default.dispatch(context, block)
            }
        }
        val videoTask = async(cancelOnResumeDispatcher + videoJob) {
            racingStore.temporaryVideoPlaybackFile(videoSaved.item)
        }
        try {
            videoTask.await()
            fail("Expected CancellationException when video playback preparation is cancelled during handoff")
        } catch (_: CancellationException) {
        }
        assertTrue(sawPlaintextVideoBeforeCancel.get())
        assertTrue(isolatedTempDir.listFiles().orEmpty().isEmpty())
    }

    @Test
    fun remainingPinAttemptsBeforeLockoutAndShortSha256MatchExpectedThresholds() = runTest {
        val currentWallMillis = AtomicLong(1_700_000_000_000L)
        val currentMonotonicMillis = AtomicLong(5_000_000L)
        fun advanceClocks(deltaSeconds: Long) {
            val deltaMillis = deltaSeconds * 1_000L
            currentWallMillis.addAndGet(deltaMillis)
            currentMonotonicMillis.addAndGet(deltaMillis)
        }

        val customStore = InMemorySecureKeyValueStore()
        val throttledStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = customStore,
            biometricsAvailable = { true },
            wallClockMillis = { currentWallMillis.get() },
            monotonicClockMillis = { currentMonotonicMillis.get() },
        )

        assertEquals(
            VaultUnlockResult.Unlocked,
            throttledStore.unlockWithBiometrics { BiometricOutcome.SUCCESS },
        )
        throttledStore.setPin("2468")
        throttledStore.lock()

        assertNull(throttledStore.remainingPinAttemptsBeforeLockout())

        assertEquals(VaultUnlockResult.InvalidPin, throttledStore.unlockWithPin("0000"))
        assertNull(throttledStore.remainingPinAttemptsBeforeLockout())

        assertEquals(VaultUnlockResult.InvalidPin, throttledStore.unlockWithPin("0000"))
        assertNull(throttledStore.remainingPinAttemptsBeforeLockout())

        assertEquals(VaultUnlockResult.InvalidPin, throttledStore.unlockWithPin("0000"))
        assertEquals(2, throttledStore.remainingPinAttemptsBeforeLockout())

        assertEquals(VaultUnlockResult.InvalidPin, throttledStore.unlockWithPin("0000"))
        assertEquals(1, throttledStore.remainingPinAttemptsBeforeLockout())

        assertTrue(throttledStore.unlockWithPin("0000") is VaultUnlockResult.LockedOut)
        assertNull(throttledStore.remainingPinAttemptsBeforeLockout())

        advanceClocks(31L)
        assertEquals(0, throttledStore.pinLockoutRemainingSeconds.value)
        assertNull(throttledStore.remainingPinAttemptsBeforeLockout())

        assertEquals(VaultUnlockResult.Unlocked, throttledStore.unlockWithPin("2468"))
        assertNull(throttledStore.remainingPinAttemptsBeforeLockout())

        throttledStore.lock()
        repeat(3) {
            assertEquals(VaultUnlockResult.InvalidPin, throttledStore.unlockWithPin("9999"))
        }
        assertEquals(2, throttledStore.remainingPinAttemptsBeforeLockout())
        assertEquals(
            VaultUnlockResult.Unlocked,
            throttledStore.unlockWithBiometrics { BiometricOutcome.SUCCESS },
        )
        assertEquals(2, throttledStore.remainingPinAttemptsBeforeLockout())

        val fullHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
        assertEquals("0123456789ab…89abcdef", EvidenceVaultStore.shortSha256(fullHash))
        assertEquals("0123456789ab…89abcdef", EvidenceVaultStore.shortSha256("  $fullHash  "))

        val exactBoundary = "0123456789abcdef01234567"
        assertEquals(24, exactBoundary.length)
        assertEquals(exactBoundary, EvidenceVaultStore.shortSha256(exactBoundary))

        val aboveBoundary = "${exactBoundary}8"
        assertEquals(25, aboveBoundary.length)
        assertEquals("0123456789ab…12345678", EvidenceVaultStore.shortSha256(aboveBoundary))

        assertEquals("abc123", EvidenceVaultStore.shortSha256("abc123"))
        assertEquals("", EvidenceVaultStore.shortSha256(""))
    }

    @Test
    fun prepareSinglePdfImagePreservesPassthroughJpegBytesAndZeroesPlaintextBuffer() = runTest {
        val jpegPayload = byteArrayOf(
            0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xE0.toByte(),
            0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00, 0x01,
            0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,
            0xFF.toByte(), 0xD9.toByte(),
        )
        val defaultProcessor = DefaultVaultImageProcessor()
        val capturedPlaintext = AtomicReference<ByteArray?>(null)
        val spyingProcessor = object : VaultImageProcessor {
            override fun downscaleToJpeg(imageData: ByteArray, maxDimension: Int, quality: Int): ByteArray? =
                defaultProcessor.downscaleToJpeg(imageData, maxDimension, quality)

            override fun blurToJpeg(
                imageData: ByteArray,
                maxDimension: Int,
                blurRadius: Int,
                quality: Int,
            ): ByteArray? = defaultProcessor.blurToJpeg(imageData, maxDimension, blurRadius, quality)

            override fun extractVideoPosterJpeg(
                videoFile: File,
                maxDimension: Int,
                quality: Int,
            ): ByteArray? = defaultProcessor.extractVideoPosterJpeg(videoFile, maxDimension, quality)

            override fun transcodeToJpeg(imageData: ByteArray, maxBytes: Int): ByteArray? =
                defaultProcessor.transcodeToJpeg(imageData, maxBytes)

            override fun preparePdfJpeg(
                imageData: ByteArray,
                mimeType: String,
                maxDimension: Int,
                quality: Int,
            ): ByteArray? {
                capturedPlaintext.set(imageData)
                return defaultProcessor.preparePdfJpeg(imageData, mimeType, maxDimension, quality)
            }
        }

        val isolatedRoot = File(sandboxRoot, "pdf-passthrough")
        val isolatedStore = EvidenceVaultStore(
            rootDir = isolatedRoot,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
            imageProcessor = spyingProcessor,
        )
        isolatedStore.setupPinAndUnlock("2468")

        val savedImage = (isolatedStore.addEvidence(
            data = jpegPayload,
            filename = "small.jpg",
            mimeType = "image/jpeg",
            isSensitiveUnder18 = false,
        ) as AddEvidenceResult.Saved).item
        val savedVideo = (isolatedStore.addEvidence(
            data = "synthetic-video-data".toByteArray(Charsets.UTF_8),
            filename = "clip.mp4",
            mimeType = "video/mp4",
            isSensitiveUnder18 = false,
        ) as AddEvidenceResult.Saved).item

        val masterKey = requireNotNull(isolatedStore.copyMasterKeyForTesting())
        val thumbFile = isolatedStore.resolvedFile("items/${savedVideo.id}.thumb.enc")
        thumbFile.writeBytes(
            AesGcmCrypto.seal(
                plaintext = jpegPayload,
                key = masterKey,
                associatedData = EvidenceVaultStore.itemThumbnailAad(savedVideo.id),
            ),
        )

        val preparedImage = isolatedStore.prepareSinglePdfImage(savedImage, masterKey)
        assertNotNull(preparedImage)
        assertArrayEquals(jpegPayload, preparedImage)
        val capturedImageBuffer = requireNotNull(capturedPlaintext.get())
        assertTrue(preparedImage !== capturedImageBuffer)
        assertTrue(capturedImageBuffer.all { byte -> byte == 0.toByte() })

        capturedPlaintext.set(null)
        val preparedVideoThumb = isolatedStore.prepareSinglePdfImage(savedVideo, masterKey)
        assertNotNull(preparedVideoThumb)
        assertArrayEquals(jpegPayload, preparedVideoThumb)
        val capturedThumbBuffer = requireNotNull(capturedPlaintext.get())
        assertTrue(preparedVideoThumb !== capturedThumbBuffer)
        assertTrue(capturedThumbBuffer.all { byte -> byte == 0.toByte() })

        val aliasedProcessor = object : VaultImageProcessor {
            override fun downscaleToJpeg(imageData: ByteArray, maxDimension: Int, quality: Int): ByteArray? = null

            override fun blurToJpeg(
                imageData: ByteArray,
                maxDimension: Int,
                blurRadius: Int,
                quality: Int,
            ): ByteArray? = null

            override fun extractVideoPosterJpeg(
                videoFile: File,
                maxDimension: Int,
                quality: Int,
            ): ByteArray? = null

            override fun transcodeToJpeg(imageData: ByteArray, maxBytes: Int): ByteArray? = null

            override fun preparePdfJpeg(
                imageData: ByteArray,
                mimeType: String,
                maxDimension: Int,
                quality: Int,
            ): ByteArray? = imageData
        }
        val aliasedStore = EvidenceVaultStore(
            rootDir = isolatedRoot,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
            imageProcessor = aliasedProcessor,
        )
        assertEquals(VaultUnlockResult.Unlocked, aliasedStore.unlockWithPin("2468"))
        assertArrayEquals(jpegPayload, aliasedStore.prepareSinglePdfImage(savedImage, masterKey))
        assertArrayEquals(jpegPayload, aliasedStore.prepareSinglePdfImage(savedVideo, masterKey))
    }

    @Test
    fun parallelThumbnailAndBlurLoadsDeduplicateProcessorCallsAndCancelOnLock() = runBlocking {
        val jpegPayload = byteArrayOf(
            0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xE0.toByte(),
            0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00, 0x01,
            0xFF.toByte(), 0xD9.toByte(),
        )
        val thumbOutput = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0x01, 0x02)
        val blurOutput = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0x03, 0x04)

        val downscaleCalls = AtomicInteger(0)
        val blurCalls = AtomicInteger(0)
        val enableDownscale = AtomicBoolean(false)
        val enableBlur = AtomicBoolean(false)
        val downscaleEntered = AtomicReference<CountDownLatch?>(null)
        val allowDownscaleFinish = AtomicReference<CountDownLatch?>(null)
        val blurEntered = AtomicReference<CountDownLatch?>(null)
        val allowBlurFinish = AtomicReference<CountDownLatch?>(null)

        val controlledProcessor = object : VaultImageProcessor {
            override fun downscaleToJpeg(imageData: ByteArray, maxDimension: Int, quality: Int): ByteArray? {
                if (!enableDownscale.get()) {
                    return null
                }
                downscaleCalls.incrementAndGet()
                downscaleEntered.get()?.countDown()
                allowDownscaleFinish.get()?.await(5, TimeUnit.SECONDS)
                return thumbOutput.copyOf()
            }

            override fun blurToJpeg(
                imageData: ByteArray,
                maxDimension: Int,
                blurRadius: Int,
                quality: Int,
            ): ByteArray? {
                if (!enableBlur.get()) {
                    return null
                }
                blurCalls.incrementAndGet()
                blurEntered.get()?.countDown()
                allowBlurFinish.get()?.await(5, TimeUnit.SECONDS)
                return blurOutput.copyOf()
            }

            override fun extractVideoPosterJpeg(
                videoFile: File,
                maxDimension: Int,
                quality: Int,
            ): ByteArray? = null

            override fun transcodeToJpeg(imageData: ByteArray, maxBytes: Int): ByteArray? = null

            override fun preparePdfJpeg(
                imageData: ByteArray,
                mimeType: String,
                maxDimension: Int,
                quality: Int,
            ): ByteArray? = null
        }

        val dedupStore = EvidenceVaultStore(
            rootDir = File(sandboxRoot, "dedup-vault"),
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
            imageProcessor = controlledProcessor,
        )
        dedupStore.setupPinAndUnlock("2468")
        val savedItem = (dedupStore.addEvidence(
            data = jpegPayload,
            filename = "photo.jpg",
            mimeType = "image/jpeg",
            isSensitiveUnder18 = false,
        ) as AddEvidenceResult.Saved).item

        enableDownscale.set(true)
        val thumbGateEntered = CountDownLatch(1)
        val thumbGateRelease = CountDownLatch(1)
        downscaleEntered.set(thumbGateEntered)
        allowDownscaleFinish.set(thumbGateRelease)

        val thumbTasks = listOf(
            EvidenceVaultStore.PERSISTED_THUMBNAIL_DIMENSION,
            EvidenceVaultStore.PERSISTED_THUMBNAIL_DIMENSION,
            EvidenceVaultStore.PERSISTED_THUMBNAIL_DIMENSION,
            200,
            240,
            300,
        ).map { dimension ->
            async(start = CoroutineStart.UNDISPATCHED) {
                dedupStore.loadThumbnailBytes(savedItem, maxDimension = dimension)
            }
        }
        assertTrue(thumbGateEntered.await(5, TimeUnit.SECONDS))
        thumbGateRelease.countDown()
        val thumbResults = thumbTasks.awaitAll()
        assertEquals(1, downscaleCalls.get())
        for (result in thumbResults) {
            assertArrayEquals(thumbOutput, result)
        }

        dedupStore.clearMemoryCaches()
        downscaleCalls.set(0)
        downscaleEntered.set(null)
        allowDownscaleFinish.set(null)
        enableBlur.set(true)
        val blurGateEntered = CountDownLatch(1)
        val blurGateRelease = CountDownLatch(1)
        blurEntered.set(blurGateEntered)
        allowBlurFinish.set(blurGateRelease)

        val blurTasks = listOf(
            EvidenceVaultStore.PERSISTED_THUMBNAIL_DIMENSION,
            EvidenceVaultStore.PERSISTED_THUMBNAIL_DIMENSION,
            200,
            300,
        ).map { dimension ->
            async(start = CoroutineStart.UNDISPATCHED) {
                dedupStore.loadBlurredThumbnailBytes(savedItem, maxDimension = dimension)
            }
        }
        assertTrue(blurGateEntered.await(5, TimeUnit.SECONDS))
        blurGateRelease.countDown()
        val blurResults = blurTasks.awaitAll()
        assertEquals(1, blurCalls.get())
        assertEquals(1, downscaleCalls.get())
        for (result in blurResults) {
            assertArrayEquals(blurOutput, result)
        }

        dedupStore.clearMemoryCaches()
        val persistedBlurFile = dedupStore.resolvedFile("items/${savedItem.id}.blur.enc")
        if (persistedBlurFile.exists()) {
            assertTrue(persistedBlurFile.delete())
        }

        val thumbCancelEntered = CountDownLatch(1)
        val thumbCancelRelease = CountDownLatch(1)
        downscaleEntered.set(thumbCancelEntered)
        allowDownscaleFinish.set(thumbCancelRelease)
        val lockedThumbTasks = (0 until 2).map {
            async(start = CoroutineStart.UNDISPATCHED) {
                dedupStore.loadThumbnailBytes(savedItem, maxDimension = 300)
            }
        }
        assertTrue(thumbCancelEntered.await(5, TimeUnit.SECONDS))
        dedupStore.lock()
        thumbCancelRelease.countDown()
        for (task in lockedThumbTasks) {
            try {
                task.await()
                fail("Expected CancellationException when locking during in-flight thumbnail load")
            } catch (_: CancellationException) {
            }
        }
        assertNull(dedupStore.cachedThumbnailBytes(savedItem.id, maxDimension = 300))

        assertEquals(VaultUnlockResult.Unlocked, dedupStore.unlockWithPin("2468"))
        downscaleEntered.set(null)
        allowDownscaleFinish.set(null)
        val blurCancelEntered = CountDownLatch(1)
        val blurCancelRelease = CountDownLatch(1)
        blurEntered.set(blurCancelEntered)
        allowBlurFinish.set(blurCancelRelease)
        val lockedBlurTasks = (0 until 2).map {
            async(start = CoroutineStart.UNDISPATCHED) {
                dedupStore.loadBlurredThumbnailBytes(savedItem, maxDimension = 300)
            }
        }
        assertTrue(blurCancelEntered.await(5, TimeUnit.SECONDS))
        dedupStore.lock()
        blurCancelRelease.countDown()
        for (task in lockedBlurTasks) {
            try {
                task.await()
                fail("Expected CancellationException when locking during in-flight blurred thumbnail load")
            } catch (_: CancellationException) {
            }
        }
        assertNull(dedupStore.cachedBlurredThumbnailBytes(savedItem.id, maxDimension = 300))
        assertFalse(persistedBlurFile.exists())
    }

    @Test
    fun zeroableByteArrayOutputStreamBoundsAllocationAndZeroesBackingBuffer() {
        val cappedStream = ZeroableByteArrayOutputStream(initialCapacity = 64 * 1024, maxBytes = 128)
        assertEquals(128, cappedStream.backingBuffer.size)
        cappedStream.close()

        val growingStream = ZeroableByteArrayOutputStream(initialCapacity = 16, maxBytes = 50)
        val payload = ByteArray(45) { index -> ((index % 250) + 1).toByte() }
        val initialBacking = growingStream.backingBuffer
        assertEquals(16, initialBacking.size)

        growingStream.write(payload, 0, 10)
        growingStream.write(payload, 10, 15)
        val grownBacking = growingStream.backingBuffer
        assertEquals(32, grownBacking.size)
        assertTrue(initialBacking.all { byte -> byte == 0.toByte() })

        growingStream.write(payload, 25, 20)
        val cappedBacking = growingStream.backingBuffer
        assertEquals(50, cappedBacking.size)
        assertTrue(grownBacking.all { byte -> byte == 0.toByte() })

        val copiedResult = growingStream.toByteArrayAndRelease()
        assertArrayEquals(payload, copiedResult)
        assertTrue(copiedResult !== cappedBacking)
        assertTrue(cappedBacking.all { byte -> byte == 0.toByte() })
        growingStream.close()
        assertArrayEquals(payload, copiedResult)

        val exactStream = ZeroableByteArrayOutputStream(initialCapacity = 16, maxBytes = 50)
        val exactPayload = ByteArray(50) { index -> ((index % 250) + 1).toByte() }
        exactStream.write(exactPayload)
        val exactBacking = exactStream.backingBuffer
        assertEquals(50, exactBacking.size)

        val handedOffResult = exactStream.toByteArrayAndRelease()
        exactStream.close()
        assertTrue(handedOffResult === exactBacking)
        assertArrayEquals(exactPayload, handedOffResult)

        val overflowStream = ZeroableByteArrayOutputStream(
            initialCapacity = 16,
            maxBytes = 32,
            onOverflow = { VaultError.FileTooLarge },
        )
        val secretChunk = ByteArray(32) { index -> ((index % 200) + 1).toByte() }
        overflowStream.write(secretChunk)
        val overflowBacking = overflowStream.backingBuffer
        assertEquals(32, overflowBacking.size)
        assertFalse(overflowBacking.all { byte -> byte == 0.toByte() })

        try {
            overflowStream.write(0x7F)
            fail("Expected VaultError.FileTooLarge on overflow")
        } catch (error: VaultError) {
            assertEquals(VaultError.FileTooLarge, error)
        } finally {
            overflowStream.close()
        }
        assertTrue(overflowBacking.all { byte -> byte == 0.toByte() })
    }

    @Test
    fun vaultPdfExporterComputesBoundedPowerOfTwoSampleSize() {
        val targetWidth = 840
        val targetHeight = 560

        assertEquals(1, VaultPdfExporter.computeBitmapSampleSize(800, 500, targetWidth, targetHeight))
        assertEquals(1, VaultPdfExporter.computeBitmapSampleSize(1200, 900, targetWidth, targetHeight))
        assertEquals(2, VaultPdfExporter.computeBitmapSampleSize(1680, 1120, targetWidth, targetHeight))
        assertEquals(4, VaultPdfExporter.computeBitmapSampleSize(4000, 3000, targetWidth, targetHeight))
        assertEquals(8, VaultPdfExporter.computeBitmapSampleSize(800, 6000, targetWidth, targetHeight))
        assertEquals(4, VaultPdfExporter.computeBitmapSampleSize(6000, 400, targetWidth, targetHeight))
        assertEquals(1, VaultPdfExporter.computeBitmapSampleSize(0, 3000, targetWidth, targetHeight))
    }

    @Test
    fun rejectsCorruptedPrecomputedSha256AndRollsBackWrittenFiles() = runTest {
        store.setupPinAndUnlock("2468")
        val payload = byteArrayOf(
            0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xE0.toByte(),
            0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00, 0x01,
            0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,
            0xFF.toByte(), 0xD9.toByte(),
        )
        assertThrowsVaultError(VaultError.CorruptedData) {
            store.addEvidence(
                data = payload,
                filename = "tampered.jpg",
                mimeType = "image/jpeg",
                who = "",
                platform = "",
                occurredNote = "",
                isSensitiveUnder18 = false,
                precomputedSha256 = "0".repeat(64),
            )
        }
        assertTrue(store.items.value.isEmpty())
        val encFiles = vaultRootDir.listFiles().orEmpty().filter { file ->
            file.name.endsWith(".enc") && file.name != "manifest.enc"
        }
        assertTrue(encFiles.isEmpty())
    }

    @Test
    fun postLockRaceBlocksMasterKeyReloadAndMediaDecryption() = runTest {
        val backingStore = InMemorySecureKeyValueStore()
        val masterKeyLoadEntered = CountDownLatch(1)
        val allowMasterKeyLoadContinue = CountDownLatch(1)
        val shouldPauseMasterKeyLoad = AtomicBoolean(false)
        val racingStore = object : SecureKeyValueStore {
            override fun loadItem(service: String, account: String): ByteArray? {
                if (shouldPauseMasterKeyLoad.get() && account.contains("masterkey")) {
                    masterKeyLoadEntered.countDown()
                    allowMasterKeyLoadContinue.await(5, TimeUnit.SECONDS)
                }
                return backingStore.loadItem(service, account)
            }

            override fun saveItem(data: ByteArray, service: String, account: String) =
                backingStore.saveItem(data, service, account)

            override fun deleteItem(service: String, account: String) =
                backingStore.deleteItem(service, account)
        }

        val raceRoot = File(sandboxRoot, "lock-race-root")
        val raceTemp = File(sandboxRoot, "lock-race-temp")
        val vault = EvidenceVaultStore(
            rootDir = raceRoot,
            tempDir = raceTemp,
            secureStore = racingStore,
            userScope = "usr_race",
            ioDispatcher = Dispatchers.IO,
        )
        vault.setupPinAndUnlock("1357")
        val saved = (
            vault.addEvidence(
                data = byteArrayOf(0x00, 0x00, 0x00, 0x18, 0x66, 0x74, 0x79, 0x70, 0x6D, 0x70, 0x34, 0x32),
                filename = "clip.mp4",
                mimeType = "video/mp4",
                who = "",
                platform = "",
                occurredNote = "",
                isSensitiveUnder18 = false,
            ) as AddEvidenceResult.Saved
            ).item

        vault.evictCachedMasterKeyForTesting()
        shouldPauseMasterKeyLoad.set(true)
        val decryptDeferred = async(Dispatchers.IO) {
            runCatching { vault.temporaryVideoPlaybackFile(saved) }
        }
        assertTrue(masterKeyLoadEntered.await(3, TimeUnit.SECONDS))
        vault.lock()
        allowMasterKeyLoadContinue.countDown()

        val outcome = decryptDeferred.await()
        assertTrue(outcome.isFailure)
        val failure = outcome.exceptionOrNull()
        assertTrue(failure is VaultError.Locked || failure is CancellationException)
        assertTrue(raceTemp.listFiles().orEmpty().isEmpty())
        vault.close()
    }

    @Test
    fun initialProbeLockedKeystoreDoesNotPoisonPinOrThrottleState() = runTest {
        val backingStore = InMemorySecureKeyValueStore()
        val probeRoot = File(sandboxRoot, "locked-probe-root")
        val probeTemp = File(sandboxRoot, "locked-probe-temp")
        val setupStore = EvidenceVaultStore(
            rootDir = probeRoot,
            tempDir = probeTemp,
            secureStore = backingStore,
            userScope = "usr_probe",
            ioDispatcher = Dispatchers.IO,
        )
        setupStore.setupPinAndUnlock("2468")
        setupStore.lock()
        repeat(EvidenceVaultStore.MAX_PIN_FAILURES_BEFORE_LOCKOUT) {
            setupStore.unlockWithPin("9999")
        }
        assertTrue(setupStore.pinLockoutRemainingSeconds.value > 0)
        setupStore.close()

        val keystoreLocked = AtomicBoolean(true)
        val lockableStore = object : SecureKeyValueStore {
            override fun loadItem(service: String, account: String): ByteArray? {
                if (keystoreLocked.get()) {
                    throw KeystoreLockedException("locked")
                }
                return backingStore.loadItem(service, account)
            }

            override fun saveItem(data: ByteArray, service: String, account: String) =
                backingStore.saveItem(data, service, account)

            override fun deleteItem(service: String, account: String) =
                backingStore.deleteItem(service, account)
        }

        val coldStore = EvidenceVaultStore(
            rootDir = probeRoot,
            tempDir = probeTemp,
            secureStore = lockableStore,
            userScope = "usr_probe",
            deferInitialProbe = true,
            ioDispatcher = Dispatchers.IO,
        )
        coldStore.hydrateInitialStateIfNeeded()
        assertTrue(coldStore.isInitialProbePending.value)
        assertFalse(coldStore.hasPin.value)
        assertEquals(0, coldStore.pinLockoutRemainingSeconds.value)

        keystoreLocked.set(false)
        coldStore.hydrateInitialStateIfNeeded()
        assertFalse(coldStore.isInitialProbePending.value)
        assertTrue(coldStore.hasPin.value)
        assertTrue(coldStore.pinLockoutRemainingSeconds.value > 0)
        coldStore.close()
    }

    @Test
    fun cancelledAddEvidenceCleansUpOrphanedEncryptedFiles() = runTest {
        val backingStore = InMemorySecureKeyValueStore()
        val blurStageEntered = CountDownLatch(1)
        val allowBlurContinue = CountDownLatch(1)
        val cancelRoot = File(sandboxRoot, "cancel-orphan-root")
        val cancelTemp = File(sandboxRoot, "cancel-orphan-temp")
        val defaultProcessor = DefaultVaultImageProcessor()
        val hookingProcessor = object : VaultImageProcessor {
            override fun downscaleToJpeg(imageData: ByteArray, maxDimension: Int, quality: Int): ByteArray? =
                imageData.copyOf()

            override fun blurToJpeg(
                imageData: ByteArray,
                maxDimension: Int,
                blurRadius: Int,
                quality: Int,
            ): ByteArray? {
                blurStageEntered.countDown()
                allowBlurContinue.await(5, TimeUnit.SECONDS)
                return imageData.copyOf()
            }

            override fun extractVideoPosterJpeg(videoFile: File, maxDimension: Int, quality: Int): ByteArray? =
                defaultProcessor.extractVideoPosterJpeg(videoFile, maxDimension, quality)

            override fun preparePdfJpeg(
                imageData: ByteArray,
                mimeType: String,
                maxDimension: Int,
                quality: Int,
            ): ByteArray? = defaultProcessor.preparePdfJpeg(imageData, mimeType, maxDimension, quality)

            override fun transcodeToJpeg(imageData: ByteArray, maxBytes: Int): ByteArray? =
                defaultProcessor.transcodeToJpeg(imageData, maxBytes)
        }
        val vault = EvidenceVaultStore(
            rootDir = cancelRoot,
            tempDir = cancelTemp,
            secureStore = backingStore,
            imageProcessor = hookingProcessor,
            userScope = "usr_cancel",
            ioDispatcher = Dispatchers.IO,
        )
        vault.setupPinAndUnlock("4321")

        val saveJob = launch(Dispatchers.IO) {
            vault.addEvidence(
                data = byteArrayOf(
                    0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xE0.toByte(),
                    0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00, 0x01,
                    0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,
                    0xFF.toByte(), 0xD9.toByte(),
                ),
                filename = "orphan.jpg",
                mimeType = "image/jpeg",
                who = "",
                platform = "",
                occurredNote = "",
                isSensitiveUnder18 = false,
            )
        }
        assertTrue(blurStageEntered.await(3, TimeUnit.SECONDS))
        saveJob.cancel()
        allowBlurContinue.countDown()
        saveJob.join()

        assertTrue(vault.items.value.isEmpty())
        val strayFiles = cancelRoot.walkTopDown().filter { file ->
            file.isFile && file.name != "manifest.enc"
        }.toList()
        assertTrue(strayFiles.isEmpty())
        vault.close()
    }

    @Test
    fun androidPdfExporterThrowsInsteadOfAsciiFallbackAndFileExportCapsDiskOutput() = runTest {
        store.setupPinAndUnlock("2468")
        val saved = (
            store.addEvidence(
                data = byteArrayOf(
                    0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xE0.toByte(),
                    0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00, 0x01,
                    0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,
                    0xFF.toByte(), 0xD9.toByte(),
                ),
                filename = "bang-chung.jpg",
                mimeType = "image/jpeg",
                who = "Nguyễn Văn Ánh",
                platform = "Nhắn tin",
                occurredNote = "Ghi chú tiếng Việt đầy đủ dấu",
                isSensitiveUnder18 = false,
            ) as AddEvidenceResult.Saved
            ).item

        val androidExporter = VaultPdfExporter(context = null, isAndroidRuntime = { true })
        try {
            androidExporter.exportPdfBytes(
                items = listOf(saved),
                exportInstant = Instant.parse("2026-12-08T10:00:00Z"),
                preparedImages = emptyMap(),
            )
            fail("Expected IOException when Android PdfDocument rendering fails")
        } catch (_: IOException) {
        }

        val fixedExportInstant = Instant.ofEpochMilli(1_765_188_000_000L)
        val uncapped = store.exportPackagePdfFile(
            items = listOf(saved),
            maxBytes = 1024L * 1024L,
            exportInstant = fixedExportInstant,
        )
        val uncappedFile = uncapped.file ?: throw AssertionError("Expected PDF file when within size cap")
        try {
            assertFalse(uncapped.exceedsMaxBytes)
            assertTrue(uncappedFile.exists())
            assertEquals(uncappedFile.length(), uncapped.byteCount)
            assertEquals(AesGcmCrypto.sha256Hex(uncappedFile.readBytes()), uncapped.sha256)
        } finally {
            uncappedFile.delete()
        }

        val capped = store.exportPackagePdfFile(
            items = listOf(saved),
            maxBytes = 64L,
            exportInstant = fixedExportInstant,
        )
        assertTrue(capped.exceedsMaxBytes)
        assertTrue(capped.byteCount > 64L)
        assertEquals(uncapped.byteCount, capped.byteCount)
        assertEquals(uncapped.sha256, capped.sha256)
        assertNull(capped.file)
    }

    @Test
    fun staleTempCleanupPreservesPostLaunchFilesAndCloseCancelsBackgroundScope() = runTest {
        val cleanupRoot = File(sandboxRoot, "cleanup-root")
        val cleanupTemp = File(sandboxRoot, "cleanup-temp")
        cleanupTemp.mkdirs()
        val staleFile = File(cleanupTemp, "keben-vplay-stale.mp4").apply {
            writeText("stale")
            setLastModified(1_000L)
        }
        val freshFile = File(cleanupTemp, "keben-vplay-fresh.mp4").apply {
            writeText("fresh")
            setLastModified(5_000L)
        }

        val vault = EvidenceVaultStore(
            rootDir = cleanupRoot,
            tempDir = cleanupTemp,
            secureStore = InMemorySecureKeyValueStore(),
            userScope = "usr_cleanup",
            ioDispatcher = Dispatchers.IO,
        )
        assertTrue(vault.isBackgroundScopeActive)
        vault.purgeStaleTemporaryArtifacts(modifiedBeforeMillis = 3_000L)
        assertFalse(staleFile.exists())
        assertTrue(freshFile.exists())

        val shareDir = File(sandboxRoot, "cleanup-share").apply { mkdirs() }
        val staleShare = File(shareDir, "old.pdf").apply {
            writeText("old")
            setLastModified(1_000L)
        }
        val freshShare = File(shareDir, "new.pdf").apply {
            writeText("new")
            setLastModified(5_000L)
        }
        AppContainer.purgeDirectoryFiles(directory = shareDir, modifiedBeforeMillis = 3_000L)
        assertFalse(staleShare.exists())
        assertTrue(freshShare.exists())

        vault.close()
        assertFalse(vault.isBackgroundScopeActive)
    }

    @Test
    fun biometricOnlyVaultWithExistingDataRefusesSilentRegenerationOnEnrollmentInvalidation() = runTest {
        val backend = EnrollmentTrackingBiometricBackend()
        val gate = KeystoreBackedBiometricStrongGate(backend)
        val authenticator = AndroidBiometricAuthenticator(
            context = ContextWrapper(null),
            cryptoGate = gate,
            ioDispatcher = Dispatchers.IO,
            precheckStatusProvider = { BiometricManager.BIOMETRIC_SUCCESS },
        )
        val bioRoot = File(sandboxRoot, "bio-only-invalidation")
        val bioStore = InMemorySecureKeyValueStore()
        val vault = EvidenceVaultStore(
            rootDirProvider = { bioRoot },
            tempDirProvider = { tempDir },
            secureStore = bioStore,
            biometricsAvailable = { true },
            ioDispatcher = Dispatchers.IO,
            biometricGate = gate,
        )

        val initialUnlock = vault.unlockWithBiometricsCrypto(
            unwrap = { iv, ciphertext, aad ->
                authenticator.runUnwrapAuthentication(
                    title = "Mở khóa",
                    subtitle = "",
                    iv = iv,
                    ciphertext = ciphertext,
                    associatedData = aad,
                    domain = BiometricGateDomain.VAULT,
                    promptRunner = { _, cryptoObject ->
                        BiometricPromptExecutionResult.Succeeded(cryptoObject)
                    },
                )
            },
            wrap = { plaintextProvider, aad, requireUnchangedEnrollment ->
                authenticator.runWrapAuthentication(
                    title = "Mở khóa",
                    subtitle = "",
                    plaintextProvider = plaintextProvider,
                    associatedData = aad,
                    requireUnchangedEnrollment = requireUnchangedEnrollment,
                    domain = BiometricGateDomain.VAULT,
                    promptRunner = { _, cryptoObject ->
                        BiometricPromptExecutionResult.Succeeded(cryptoObject)
                    },
                )
            },
        )
        assertEquals(VaultUnlockResult.Unlocked, initialUnlock)
        assertEquals(1, backend.generateCount)
        assertFalse(vault.hasPin.value)

        val saved = (
            vault.addEvidence(
                data = "biometric-only-protected-payload".toByteArray(Charsets.UTF_8),
                filename = "evidence.jpg",
                mimeType = "image/jpeg",
                isSensitiveUnder18 = false,
            ) as AddEvidenceResult.Saved
            ).item
        vault.lock()

        backend.invalidateEnrollment()

        val invalidatedUnlock = vault.unlockWithBiometricsCrypto(
            unwrap = { iv, ciphertext, aad ->
                authenticator.runUnwrapAuthentication(
                    title = "Mở khóa",
                    subtitle = "",
                    iv = iv,
                    ciphertext = ciphertext,
                    associatedData = aad,
                    domain = BiometricGateDomain.VAULT,
                    promptRunner = { _, cryptoObject ->
                        BiometricPromptExecutionResult.Succeeded(cryptoObject)
                    },
                )
            },
            wrap = { plaintextProvider, aad, requireUnchangedEnrollment ->
                authenticator.runWrapAuthentication(
                    title = "Mở khóa",
                    subtitle = "",
                    plaintextProvider = plaintextProvider,
                    associatedData = aad,
                    requireUnchangedEnrollment = requireUnchangedEnrollment,
                    domain = BiometricGateDomain.VAULT,
                    promptRunner = { _, cryptoObject ->
                        BiometricPromptExecutionResult.Succeeded(cryptoObject)
                    },
                )
            },
        )
        assertEquals(VaultUnlockResult.Failed, invalidatedUnlock)
        assertFalse(vault.isUnlocked.value)
        assertEquals(1, backend.generateCount)

        val legacyRoot = File(sandboxRoot, "bio-only-legacy-v1-invalidation")
        val legacyBioStore = InMemorySecureKeyValueStore()
        val legacyDek = AesGcmCrypto.generateRandomKey()
        legacyBioStore.saveItem(
            data = legacyDek,
            service = EvidenceVaultStore.KEYSTORE_SERVICE,
            account = EvidenceVaultStore.MASTER_KEY_ACCOUNT_PREFIX,
        )
        legacyRoot.mkdirs()
        File(legacyRoot, "manifest.enc").writeBytes(
            AesGcmCrypto.seal(
                plaintext = "[]".toByteArray(Charsets.UTF_8),
                key = legacyDek,
            ),
        )
        val legacyVault = EvidenceVaultStore(
            rootDirProvider = { legacyRoot },
            tempDirProvider = { tempDir },
            secureStore = legacyBioStore,
            biometricsAvailable = { true },
            ioDispatcher = Dispatchers.IO,
            biometricGate = gate,
        )
        val observedRequireUnchanged = AtomicBoolean(false)
        val legacyInvalidatedUnlock = legacyVault.unlockWithBiometricsCrypto(
            unwrap = { iv, ciphertext, aad ->
                authenticator.runUnwrapAuthentication(
                    title = "Mở khóa",
                    subtitle = "",
                    iv = iv,
                    ciphertext = ciphertext,
                    associatedData = aad,
                    domain = BiometricGateDomain.VAULT,
                    promptRunner = { _, cryptoObject ->
                        BiometricPromptExecutionResult.Succeeded(cryptoObject)
                    },
                )
            },
            wrap = { plaintextProvider, aad, requireUnchangedEnrollment ->
                observedRequireUnchanged.set(requireUnchangedEnrollment)
                authenticator.runWrapAuthentication(
                    title = "Mở khóa",
                    subtitle = "",
                    plaintextProvider = plaintextProvider,
                    associatedData = aad,
                    requireUnchangedEnrollment = requireUnchangedEnrollment,
                    domain = BiometricGateDomain.VAULT,
                    promptRunner = { _, cryptoObject ->
                        BiometricPromptExecutionResult.Succeeded(cryptoObject)
                    },
                )
            },
        )
        assertTrue(observedRequireUnchanged.get())
        assertEquals(VaultUnlockResult.Failed, legacyInvalidatedUnlock)
        assertEquals(1, backend.generateCount)
        assertNotNull(saved.id)
        vault.close()
        legacyVault.close()
    }

    @Test
    fun dekIsCryptographicallyUnwrappedViaBiometricOrPinSlotAndFailsClosedOnTamper() = runTest {
        val backend = EnrollmentTrackingBiometricBackend()
        val gate = KeystoreBackedBiometricStrongGate(backend)
        val authenticator = AndroidBiometricAuthenticator(
            context = ContextWrapper(null),
            cryptoGate = gate,
            ioDispatcher = Dispatchers.IO,
            precheckStatusProvider = { BiometricManager.BIOMETRIC_SUCCESS },
        )
        val slotRoot = File(sandboxRoot, "dek-slots-root")
        val slotStore = InMemorySecureKeyValueStore()
        val vault = EvidenceVaultStore(
            rootDirProvider = { slotRoot },
            tempDirProvider = { tempDir },
            secureStore = slotStore,
            biometricsAvailable = { true },
            ioDispatcher = Dispatchers.IO,
            onPinUnlocked = { authenticator.resetEnrollmentInvalidation(BiometricGateDomain.VAULT) },
            biometricGate = gate,
            isBiometricEnrollmentValid = { authenticator.isEnrollmentValid(BiometricGateDomain.VAULT) },
        )

        suspend fun runBioUnlock(): VaultUnlockResult {
            return vault.unlockWithBiometricsCrypto(
                unwrap = { iv, ciphertext, aad ->
                    authenticator.runUnwrapAuthentication(
                        title = "Mở khóa",
                        subtitle = "",
                        iv = iv,
                        ciphertext = ciphertext,
                        associatedData = aad,
                        domain = BiometricGateDomain.VAULT,
                        promptRunner = { _, cryptoObject ->
                            BiometricPromptExecutionResult.Succeeded(cryptoObject)
                        },
                    )
                },
                wrap = { plaintextProvider, aad, requireUnchangedEnrollment ->
                    authenticator.runWrapAuthentication(
                        title = "Mở khóa",
                        subtitle = "",
                        plaintextProvider = plaintextProvider,
                        associatedData = aad,
                        requireUnchangedEnrollment = requireUnchangedEnrollment,
                        domain = BiometricGateDomain.VAULT,
                        promptRunner = { _, cryptoObject ->
                            BiometricPromptExecutionResult.Succeeded(cryptoObject)
                        },
                    )
                },
            )
        }

        assertEquals(VaultUnlockResult.Unlocked, runBioUnlock())
        vault.setPin("2468")
        val secretBytes = "cryptographically-wrapped-dek-payload".toByteArray(Charsets.UTF_8)
        val saved = (
            vault.addEvidence(
                data = secretBytes,
                filename = "proof.mp4",
                mimeType = "video/mp4",
                isSensitiveUnder18 = false,
            ) as AddEvidenceResult.Saved
            ).item
        assertNull(
            slotStore.loadItem(
                EvidenceVaultStore.KEYSTORE_SERVICE,
                EvidenceVaultStore.MASTER_KEY_ACCOUNT_PREFIX,
            ),
        )
        val storedEnvelopeBytes = requireNotNull(
            slotStore.loadItem(
                EvidenceVaultStore.KEYSTORE_SERVICE,
                EvidenceVaultStore.MASTER_KEY_V2_ACCOUNT_PREFIX,
            ),
        )
        val storedEnvelope = KeBenJson.decodeFromString(
            VaultMasterKeyEnvelopeV2.serializer(),
            storedEnvelopeBytes.toString(Charsets.UTF_8),
        )
        assertNotNull(storedEnvelope.biometricSlot)
        assertNotNull(storedEnvelope.pinSlot)
        vault.lock()

        assertEquals(VaultUnlockResult.Unlocked, runBioUnlock())
        assertArrayEquals(secretBytes, vault.decryptedData(saved))
        vault.lock()

        backend.replaceWithDifferentKey(BiometricGateDomain.VAULT.keyAlias)
        assertEquals(VaultUnlockResult.Failed, runBioUnlock())
        assertFalse(vault.isUnlocked.value)

        backend.invalidateEnrollment()
        assertEquals(VaultUnlockResult.Failed, runBioUnlock())

        assertEquals(VaultUnlockResult.Unlocked, vault.unlockWithPin("2468"))
        assertArrayEquals(secretBytes, vault.decryptedData(saved))
        vault.lock()

        assertEquals(VaultUnlockResult.Unlocked, runBioUnlock())
        assertArrayEquals(secretBytes, vault.decryptedData(saved))
        vault.lock()

        val validEnvelopeBytes = requireNotNull(
            slotStore.loadItem(
                EvidenceVaultStore.KEYSTORE_SERVICE,
                EvidenceVaultStore.MASTER_KEY_V2_ACCOUNT_PREFIX,
            ),
        )
        val validEnvelope = KeBenJson.decodeFromString(
            VaultMasterKeyEnvelopeV2.serializer(),
            validEnvelopeBytes.toString(Charsets.UTF_8),
        )
        val corruptedPinSlot = requireNotNull(validEnvelope.pinSlot).copy(
            ciphertext = Base64.getEncoder().encodeToString(AesGcmCrypto.generateRandomBytes(48)),
        )
        slotStore.saveItem(
            data = KeBenJson.encodeToString(
                VaultMasterKeyEnvelopeV2.serializer(),
                validEnvelope.copy(pinSlot = corruptedPinSlot),
            ).toByteArray(Charsets.UTF_8),
            service = EvidenceVaultStore.KEYSTORE_SERVICE,
            account = EvidenceVaultStore.MASTER_KEY_V2_ACCOUNT_PREFIX,
        )
        assertEquals(VaultUnlockResult.CorruptedData, vault.unlockWithPin("2468"))
        assertFalse(vault.isUnlocked.value)
        vault.close()
    }

    @Test
    fun v3VaultMigratesLegacyUnboundFilesAndRejectsLegacyCiphertextSubstitution() = runTest {
        val migrationRoot = File(sandboxRoot, "v3-migration-root")
        val itemsDir = File(migrationRoot, "items").apply { mkdirs() }
        val migrationStore = InMemorySecureKeyValueStore()
        val legacyMasterKey = AesGcmCrypto.generateRandomKey()
        migrationStore.saveItem(
            data = legacyMasterKey,
            service = EvidenceVaultStore.KEYSTORE_SERVICE,
            account = EvidenceVaultStore.MASTER_KEY_ACCOUNT_PREFIX,
        )
        val pinSalt = AesGcmCrypto.generateRandomBytes(16)
        val pinDigest = Pbkdf2Crypto.derivePbkdf2Sha256("1357", pinSalt, Pbkdf2Crypto.ITERATIONS)
        val pinRecord = StoredPinRecord(
            algorithm = PinHashAlgorithm.PBKDF2_SHA256,
            salt = Base64.getEncoder().encodeToString(pinSalt),
            iterations = Pbkdf2Crypto.ITERATIONS,
            digest = Base64.getEncoder().encodeToString(pinDigest),
        )
        migrationStore.saveItem(
            data = KeBenJson.encodeToString(StoredPinRecord.serializer(), pinRecord)
                .toByteArray(Charsets.UTF_8),
            service = EvidenceVaultStore.KEYSTORE_SERVICE,
            account = EvidenceVaultStore.PIN_ACCOUNT_PREFIX,
        )

        val itemId = "item-legacy-01"
        val itemPayload = "legacy-v1-evidence-payload-bytes".toByteArray(Charsets.UTF_8)
        val thumbPayload = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xE0.toByte(), 0x01, 0x02)
        val blurPayload = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xE0.toByte(), 0x03, 0x04)
        val legacyItem = VaultItem(
            id = itemId,
            createdAtIso = Instant.now().toString(),
            sha256Hash = EvidenceVaultStore.sha256Hex(itemPayload),
            mimeType = "video/mp4",
            filename = "legacy.mp4",
            encryptedRelPath = "items/$itemId.enc",
            byteSize = itemPayload.size.toLong(),
        )
        val manifestFile = File(migrationRoot, "manifest.enc")
        val itemFile = File(itemsDir, "$itemId.enc")
        val thumbFile = File(itemsDir, "$itemId.thumb.enc")
        val blurFile = File(itemsDir, "$itemId.blur.enc")
        manifestFile.writeBytes(
            AesGcmCrypto.seal(
                plaintext = KeBenJson.encodeToString(
                    kotlinx.serialization.builtins.ListSerializer(VaultItem.serializer()),
                    listOf(legacyItem),
                ).toByteArray(Charsets.UTF_8),
                key = legacyMasterKey,
                associatedData = ByteArray(0),
            ),
        )
        itemFile.writeBytes(AesGcmCrypto.seal(itemPayload, legacyMasterKey, associatedData = ByteArray(0)))
        thumbFile.writeBytes(AesGcmCrypto.seal(thumbPayload, legacyMasterKey, associatedData = ByteArray(0)))
        blurFile.writeBytes(AesGcmCrypto.seal(blurPayload, legacyMasterKey, associatedData = ByteArray(0)))

        assertFalse(AesGcmCrypto.isV3File(manifestFile))
        assertFalse(AesGcmCrypto.isV3File(itemFile))
        assertFalse(AesGcmCrypto.isV3File(thumbFile))
        assertFalse(AesGcmCrypto.isV3File(blurFile))

        val vault = EvidenceVaultStore(
            rootDir = migrationRoot,
            tempDir = tempDir,
            secureStore = migrationStore,
            biometricsAvailable = { false },
        )
        assertEquals(VaultUnlockResult.Unlocked, vault.unlockWithPin("1357"))
        assertTrue(AesGcmCrypto.isV3File(manifestFile))
        assertTrue(AesGcmCrypto.isV3File(itemFile))
        assertTrue(AesGcmCrypto.isV3File(thumbFile))
        assertTrue(AesGcmCrypto.isV3File(blurFile))
        assertNotNull(
            migrationStore.loadItem(
                EvidenceVaultStore.KEYSTORE_SERVICE,
                EvidenceVaultStore.FORMAT_V3_MARKER_ACCOUNT_PREFIX,
            ),
        )
        assertNull(
            migrationStore.loadItem(
                EvidenceVaultStore.KEYSTORE_SERVICE,
                EvidenceVaultStore.MASTER_KEY_ACCOUNT_PREFIX,
            ),
        )
        assertArrayEquals(itemPayload, vault.decryptedData(legacyItem))

        itemFile.writeBytes(AesGcmCrypto.seal(itemPayload, legacyMasterKey, associatedData = ByteArray(0)))
        assertThrowsVaultError(VaultError.CorruptedData) {
            vault.decryptedData(legacyItem)
        }
        assertThrowsVaultError(VaultError.CorruptedData) {
            vault.decryptToTemporaryFile(legacyItem)
        }

        manifestFile.writeBytes(
            AesGcmCrypto.seal(
                plaintext = "[]".toByteArray(Charsets.UTF_8),
                key = legacyMasterKey,
                associatedData = ByteArray(0),
            ),
        )
        vault.lock()
        assertEquals(VaultUnlockResult.CorruptedData, vault.unlockWithPin("1357"))
        vault.close()
    }

    @Test
    fun sanitizedScopePreservesUuidAndDisambiguatesReplacedCharacters() {
        val uuid = "550e8400-e29b-41d4-a716-446655440000"
        assertEquals(uuid, EvidenceVaultStore.sanitizedScope(uuid))
        assertEquals("usr_123-abc", EvidenceVaultStore.sanitizedScope("usr_123-abc"))

        val dotScope = requireNotNull(EvidenceVaultStore.sanitizedScope("user.a"))
        val colonScope = requireNotNull(EvidenceVaultStore.sanitizedScope("user:a"))
        val slashScope = requireNotNull(EvidenceVaultStore.sanitizedScope("user/a"))
        assertTrue(dotScope.startsWith("user_a_"))
        assertNotEquals(dotScope, colonScope)
        assertNotEquals(dotScope, slashScope)
        assertNotEquals(colonScope, slashScope)
    }

    private class EnrollmentTrackingBiometricBackend : BiometricKeyStoreBackend {
        private val keys = HashMap<String, SecretKey>()
        private val invalidatedAliases = HashSet<String>()
        var generateCount: Int = 0
            private set

        fun invalidateEnrollment() {
            invalidatedAliases.addAll(keys.keys)
        }

        fun replaceWithDifferentKey(alias: String) {
            val generator = KeyGenerator.getInstance("AES")
            generator.init(256)
            keys[alias] = generator.generateKey()
            invalidatedAliases.remove(alias)
        }

        override fun loadExistingKey(alias: String): SecretKey? = keys[alias]

        override fun deleteKeyBestEffort(alias: String) {
            keys.remove(alias)
            invalidatedAliases.remove(alias)
        }

        override fun generateStrongBiometricKey(alias: String): SecretKey {
            val generator = KeyGenerator.getInstance("AES")
            generator.init(256)
            val generated = generator.generateKey()
            keys[alias] = generated
            invalidatedAliases.remove(alias)
            generateCount += 1
            return generated
        }

        override fun initEncryptCipher(secretKey: SecretKey): Cipher {
            if (isKeyInvalidated(secretKey)) {
                throw KeyPermanentlyInvalidatedException()
            }
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            val iv = AesGcmCrypto.generateRandomBytes(12)
            cipher.init(Cipher.ENCRYPT_MODE, secretKey, GCMParameterSpec(128, iv))
            return cipher
        }

        override fun initDecryptCipher(secretKey: SecretKey, iv: ByteArray): Cipher {
            if (isKeyInvalidated(secretKey)) {
                throw KeyPermanentlyInvalidatedException()
            }
            val cipher = Cipher.getInstance("AES/GCM/NoPadding")
            cipher.init(Cipher.DECRYPT_MODE, secretKey, GCMParameterSpec(128, iv))
            return cipher
        }

        private fun isKeyInvalidated(secretKey: SecretKey): Boolean {
            return keys.any { (alias, stored) -> stored === secretKey && alias in invalidatedAliases }
        }
    }

    private suspend fun assertThrowsVaultError(
        expected: VaultError,
        block: suspend () -> Unit,
    ) {
        try {
            block()
            fail("Expected VaultError.$expected to be thrown")
        } catch (actual: VaultError) {
            assertEquals(expected, actual)
        }
    }

    private fun startsWithBytes(target: ByteArray, prefix: ByteArray): Boolean {
        if (target.size < prefix.size) {
            return false
        }
        for (index in prefix.indices) {
            if (target[index] != prefix[index]) {
                return false
            }
        }
        return true
    }
}
