package com.keben.app

import android.content.ContextWrapper
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricPrompt
import com.keben.app.app.ActiveStudentSheet
import com.keben.app.app.AppContainer
import com.keben.app.app.AppState
import com.keben.app.app.StudentSheetHostViewModel
import com.keben.app.app.shouldRunFriendRealtimeStream
import com.keben.app.core.media.MediaBitmapSupport
import com.keben.app.core.models.CaseCategory
import com.keben.app.core.models.KeBenJson
import com.keben.app.core.models.StaffPortalHelpers
import com.keben.app.core.notifications.CHANNEL_MESSAGES_SOUND
import com.keben.app.core.notifications.buildNotificationSoundUriString
import com.keben.app.core.security.AesGcmCrypto
import com.keben.app.core.security.AndroidBiometricAuthenticator
import com.keben.app.core.security.BiometricCryptoPrepareResult
import com.keben.app.core.security.BiometricGateDomain
import com.keben.app.core.security.BiometricKeyStoreBackend
import com.keben.app.core.security.BiometricOutcome
import com.keben.app.core.security.BiometricPromptExecutionResult
import com.keben.app.core.security.BiometricStrongGate
import com.keben.app.core.security.KeystoreBackedBiometricStrongGate
import com.keben.app.core.security.Pbkdf2Crypto
import com.keben.app.core.security.SecureKeyValueStore
import com.keben.app.features.cases.CaseEvidenceError
import com.keben.app.features.cases.CaseEvidenceSupport
import com.keben.app.features.cases.StagedCaseEvidence
import com.keben.app.features.report.CrossTabReportDraft
import com.keben.app.features.report.ReportFlowDraftState
import com.keben.app.features.report.ReportFlowDraftViewModel
import com.keben.app.features.report.ReportStep
import com.keben.app.features.vault.AddEvidenceResult
import com.keben.app.features.vault.DefaultVaultImageProcessor
import com.keben.app.features.vault.EvidenceVaultStore
import com.keben.app.features.vault.PinHashAlgorithm
import com.keben.app.features.vault.StoredPinRecord
import com.keben.app.features.vault.VaultError
import com.keben.app.features.vault.VaultUnlockResult
import com.keben.app.features.wellness.ActiveWellnessSheet
import com.keben.app.features.wellness.WellnessDraftHostViewModel
import com.keben.app.features.wellness.Who5DraftViewModel
import java.io.ByteArrayOutputStream
import java.io.File
import java.nio.file.Files
import java.security.InvalidAlgorithmParameterException
import java.util.Base64
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

private class Wave7MemoryKeyValueStore : SecureKeyValueStore {
    private val storeLock = Any()
    private val map = HashMap<String, ByteArray>()

    override fun loadItem(service: String, account: String): ByteArray? =
        synchronized(storeLock) { map["$service|$account"]?.copyOf() }

    override fun saveItem(data: ByteArray, service: String, account: String) {
        synchronized(storeLock) { map["$service|$account"] = data.copyOf() }
    }

    override fun deleteItem(service: String, account: String) {
        synchronized(storeLock) { map.remove("$service|$account") }
    }
}

private class FakeBiometricKeyStoreBackend(
    var failKeyGeneration: Boolean = false,
) : BiometricKeyStoreBackend {
    private val keys = HashMap<String, SecretKey>()

    override fun loadExistingKey(alias: String): SecretKey? = keys[alias]

    override fun deleteKeyBestEffort(alias: String) {
        keys.remove(alias)
    }

    override fun generateStrongBiometricKey(alias: String): SecretKey {
        if (failKeyGeneration) {
            throw InvalidAlgorithmParameterException("No biometrics enrolled")
        }
        val generator = KeyGenerator.getInstance("AES")
        generator.init(256)
        val generated = generator.generateKey()
        keys[alias] = generated
        return generated
    }

    override fun initEncryptCipher(secretKey: SecretKey): Cipher {
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        val iv = AesGcmCrypto.generateRandomBytes(12)
        cipher.init(Cipher.ENCRYPT_MODE, secretKey, GCMParameterSpec(128, iv))
        return cipher
    }
}

class Wave7SecurityAndRegressionTest {
    private lateinit var sandboxRoot: File
    private lateinit var vaultRootDir: File
    private lateinit var tempDir: File
    private lateinit var secureStore: Wave7MemoryKeyValueStore

    @Before
    fun setUp() {
        sandboxRoot = Files.createTempDirectory("keben-wave7-sec-").toFile()
        vaultRootDir = File(sandboxRoot, "keben_vault")
        tempDir = File(sandboxRoot, "vault_temp")
        secureStore = Wave7MemoryKeyValueStore()
    }

    @After
    fun tearDown() {
        sandboxRoot.deleteRecursively()
    }

    @Test
    fun biometricGateFailsClosedWhenKeyAbsentAndResetFailureDoesNotBypass() {
        val backend = FakeBiometricKeyStoreBackend(failKeyGeneration = false)
        val gate = KeystoreBackedBiometricStrongGate(backend)

        val initialMissing = gate.prepareCryptoObject(
            domain = BiometricGateDomain.VAULT,
            allowRegenerateOnInvalidation = false,
        )
        assertEquals(BiometricCryptoPrepareResult.InvalidatedByEnrollment, initialMissing)

        assertTrue(gate.resetGateKey(BiometricGateDomain.VAULT))
        val readyAfterReset = gate.prepareCryptoObject(
            domain = BiometricGateDomain.VAULT,
            allowRegenerateOnInvalidation = false,
        )
        assertTrue(readyAfterReset is BiometricCryptoPrepareResult.Ready)

        backend.failKeyGeneration = true
        assertFalse(gate.resetGateKey(BiometricGateDomain.VAULT))

        backend.failKeyGeneration = false
        val afterFailedReset = gate.prepareCryptoObject(
            domain = BiometricGateDomain.VAULT,
            allowRegenerateOnInvalidation = false,
        )
        assertEquals(BiometricCryptoPrepareResult.InvalidatedByEnrollment, afterFailedReset)
    }

    @Test
    fun biometricAuthenticatorRejectsSubstitutedCipherAndRunsResetOnIoDispatcher() = runBlocking {
        val verifiedCalled = AtomicBoolean(false)
        val resetThreadName = AtomicBoolean(false)
        val preparedCipher = Cipher.getInstance("AES/GCM/NoPadding")
        val substitutedCipher = Cipher.getInstance("AES/GCM/NoPadding")
        val customGate = object : BiometricStrongGate {
            override fun prepareCryptoObject(
                domain: BiometricGateDomain,
                allowRegenerateOnInvalidation: Boolean,
            ): BiometricCryptoPrepareResult = BiometricCryptoPrepareResult.Ready(
                BiometricPrompt.CryptoObject(preparedCipher),
            )

            override fun verifyAuthenticatedResult(cryptoObject: BiometricPrompt.CryptoObject?): Boolean {
                verifiedCalled.set(true)
                return cryptoObject?.cipher === preparedCipher
            }

            override fun resetGateKey(domain: BiometricGateDomain): Boolean {
                resetThreadName.set(Thread.currentThread().name.startsWith("wave7-bio-io"))
                return true
            }
        }
        val executor = Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, "wave7-bio-io-worker")
        }
        val ioDispatcher = executor.asCoroutineDispatcher()
        try {
            val authenticator = AndroidBiometricAuthenticator(
                context = ContextWrapper(null),
                cryptoGate = customGate,
                ioDispatcher = ioDispatcher,
                precheckStatusProvider = { BiometricManager.BIOMETRIC_SUCCESS },
            )

            val forgedOutcome = authenticator.runAuthentication(
                title = "Mở khóa",
                subtitle = "",
                requireUnchangedEnrollment = true,
                domain = BiometricGateDomain.VAULT,
                promptRunner = { _, _ ->
                    BiometricPromptExecutionResult.Succeeded(BiometricPrompt.CryptoObject(substitutedCipher))
                },
            )
            assertEquals(BiometricOutcome.FAILED, forgedOutcome)
            assertFalse(verifiedCalled.get())

            val validOutcome = authenticator.runAuthentication(
                title = "Mở khóa",
                subtitle = "",
                requireUnchangedEnrollment = true,
                domain = BiometricGateDomain.VAULT,
                promptRunner = { _, cryptoObject ->
                    BiometricPromptExecutionResult.Succeeded(cryptoObject)
                },
            )
            assertEquals(BiometricOutcome.SUCCESS, validOutcome)
            assertTrue(verifiedCalled.get())

            val resetResult = authenticator.resetEnrollmentInvalidation(BiometricGateDomain.PASSCODE)
            assertTrue(resetResult)
            assertTrue(resetThreadName.get())
        } finally {
            ioDispatcher.close()
            executor.shutdownNow()
        }
    }

    @Test
    fun caseEvidenceStageImageBytesStripsExifGpsAndHashesSanitizedPayload() = runBlocking {
        val rawJpeg = buildOrientationOneJpegWithGps("GPS_COORDS_10.76_106.66")
        val rawSha256 = AesGcmCrypto.sha256Hex(rawJpeg)

        val staged = CaseEvidenceSupport.stageImageBytes(
            rawBytes = rawJpeg.copyOf(),
            rawSha256 = rawSha256,
            suggestedMime = "image/jpeg",
        )
        val uploadBytes = requireNotNull(staged.uploadBytes)
        val uploadText = String(uploadBytes, Charsets.ISO_8859_1)
        assertFalse(uploadText.contains("Exif"))
        assertFalse(uploadText.contains("GPS_COORDS_10.76_106.66"))
        assertEquals(AesGcmCrypto.sha256Hex(uploadBytes), staged.sha256Hash)
        assertNotEquals(rawSha256, staged.sha256Hash)
        assertEquals(uploadBytes.size.toLong(), staged.byteCount)
    }

    @Test
    fun caseEvidenceStageFromVaultItemDefersBytesAndUsesConstantTimeEquality() = runBlocking {
        val vault = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
        )
        vault.setupPinAndUnlock("2468")
        val payload = ByteArray(16_384) { index -> (index and 0xFF).toByte() }
        val added = vault.addEvidence(
            data = payload,
            filename = "clip.mp4",
            mimeType = "video/mp4",
            occurredNote = "test clip",
        ) as AddEvidenceResult.Saved
        val staged = CaseEvidenceSupport.stageFromVaultItem(
            vault = vault,
            item = added.item,
            sensitiveUnder18 = false,
        )
        assertNull(staged.uploadBytes)
        assertEquals(added.item, staged.vaultSourceItem)
        assertTrue(staged.hasUploadPayload)
        assertTrue(staged.isFromVault)

        val stripped = staged.strippedForSensitiveMode()
        assertNull(stripped.vaultSourceItem)
        assertNull(stripped.uploadBytes)
        assertFalse(stripped.hasUploadPayload)
        assertTrue(stripped.isSensitiveUnder18)

        val firstCopy = StagedCaseEvidence(
            filename = "photo.jpg",
            mimeType = "image/jpeg",
            sha256Hash = "abc123",
            byteCount = 4L,
            uploadBytes = byteArrayOf(1, 2, 3, 4),
            blurredPreview = null,
            clearPreview = null,
            isVideo = false,
            isFromVault = false,
            isSensitiveUnder18 = false,
        )
        val secondCopy = firstCopy.copy(uploadBytes = byteArrayOf(9, 9, 9, 9))
        assertEquals(firstCopy, secondCopy)
        assertEquals(firstCopy.hashCode(), secondCopy.hashCode())
    }

    @Test
    fun friendRealtimeStreamPausesWhilePasscodeLockedAndResumesOnUnlock() {
        assertFalse(
            shouldRunFriendRealtimeStream(
                isForegroundVisible = true,
                role = AppState.STUDENT_ROLE,
                isPasscodeUnlocked = false,
            ),
        )
        assertTrue(
            shouldRunFriendRealtimeStream(
                isForegroundVisible = true,
                role = AppState.STUDENT_ROLE,
                isPasscodeUnlocked = true,
            ),
        )
        assertFalse(
            shouldRunFriendRealtimeStream(
                isForegroundVisible = false,
                role = AppState.STUDENT_ROLE,
                isPasscodeUnlocked = true,
            ),
        )
        assertFalse(
            shouldRunFriendRealtimeStream(
                isForegroundVisible = true,
                role = "counselor",
                isPasscodeUnlocked = true,
            ),
        )
    }

    @Test
    fun vaultEnforcesDomainUuidAadSha256IntegrityAndLegacyFallback(): Unit = runBlocking {
        val vault = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
        )
        vault.setupPinAndUnlock("2468")
        val payloadA = "vault-payload-alpha-1234567890".toByteArray(Charsets.UTF_8)
        val payloadB = "vault-payload-bravo-0987654321".toByteArray(Charsets.UTF_8)

        val addedA = vault.addEvidence(
            data = payloadA,
            filename = "alpha.mp4",
            mimeType = "video/mp4",
            occurredNote = "alpha",
        ) as AddEvidenceResult.Saved
        val addedB = vault.addEvidence(
            data = payloadB,
            filename = "bravo.mp4",
            mimeType = "video/mp4",
            occurredNote = "bravo",
        ) as AddEvidenceResult.Saved
        assertArrayEquals(payloadA, vault.decryptedData(addedA.item))

        val fileA = File(vaultRootDir, addedA.item.encryptedRelPath)
        val fileB = File(vaultRootDir, addedB.item.encryptedRelPath)
        val originalAEnc = fileA.readBytes()

        fileA.writeBytes(fileB.readBytes())
        assertThrowsCorruptedVault { vault.decryptedData(addedA.item) }
        assertThrowsCorruptedVault { vault.decryptToTemporaryFile(addedA.item) }
        assertThrowsCorruptedVault { vault.temporaryVideoPlaybackFile(addedA.item) }

        val vaultKey = requireNotNull(vault.copyMasterKeyForTesting())
        val wrongPlaintext = "tampered-but-valid-aad".toByteArray(Charsets.UTF_8)
        val validItemAad = "KBNV3:item:${addedA.item.id}".toByteArray(Charsets.UTF_8)
        fileA.writeBytes(AesGcmCrypto.seal(wrongPlaintext, vaultKey, associatedData = validItemAad))
        assertThrowsCorruptedVault { vault.decryptedData(addedA.item) }
        assertThrowsCorruptedVault { vault.decryptToTemporaryFile(addedA.item) }
        assertThrowsCorruptedVault { vault.temporaryVideoPlaybackFile(addedA.item) }

        val legacyV1Ciphertext = AesGcmCrypto.seal(payloadA, vaultKey, associatedData = ByteArray(0))
        fileA.writeBytes(legacyV1Ciphertext)
        assertThrowsCorruptedVault { vault.decryptedData(addedA.item) }

        AesGcmCrypto.sealToFile(
            input = payloadA.inputStream(),
            key = vaultKey,
            destination = fileA,
            syncToDisk = false,
            associatedData = ByteArray(0),
        )
        assertThrowsCorruptedVault { vault.decryptedData(addedA.item) }

        fileA.writeBytes(originalAEnc)
        val playbackFile = vault.temporaryVideoPlaybackFile(addedA.item)
        assertArrayEquals(payloadA, playbackFile.readBytes())
        playbackFile.delete()
    }

    @Test
    fun vaultCleanupProtectsActiveStagingTmpAndSweepsCrashOrphans() {
        tempDir.mkdirs()
        val itemsDir = File(vaultRootDir, "items").apply { mkdirs() }

        val activeVideoDest = File(tempDir, "keben-vplay-active.mp4")
        val activeVideoStaging = File(tempDir, "keben-vplay-active.mp4.1234-staging.tmp")
        val orphanVideo = File(tempDir, "keben-vplay-orphan.mp4")
        val orphanVideoStaging = File(tempDir, "keben-vplay-orphan.mp4.dead.tmp")
        activeVideoStaging.writeText("in-flight")
        orphanVideo.writeText("orphan")
        orphanVideoStaging.writeText("orphan-tmp")

        val protectedPaths = setOf(activeVideoDest.absolutePath)
        EvidenceVaultStore.performTemporaryCleanup(
            directory = tempDir,
            olderThanMillis = 0L,
            includeMediaTemps = true,
            nowMillis = System.currentTimeMillis() + 60_000L,
            protectedPaths = protectedPaths,
        )
        assertTrue(activeVideoStaging.exists())
        assertFalse(orphanVideo.exists())
        assertFalse(orphanVideoStaging.exists())

        val staleVaultRootTmp = File(vaultRootDir, "manifest.enc.orphan.tmp").apply { writeText("x") }
        val staleVaultItemTmp = File(itemsDir, "item1.enc.orphan.tmp").apply { writeText("y") }
        val validEncryptedItem = File(itemsDir, "item1.enc").apply { writeText("keep") }
        val oldTimestamp = System.currentTimeMillis() - 60_000L
        staleVaultRootTmp.setLastModified(oldTimestamp)
        staleVaultItemTmp.setLastModified(oldTimestamp)

        val vault = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
        )
        vault.purgeStaleTemporaryArtifacts(modifiedBeforeMillis = System.currentTimeMillis() - 10_000L)
        assertFalse(staleVaultRootTmp.exists())
        assertFalse(staleVaultItemTmp.exists())
        assertTrue(validEncryptedItem.exists())

        AppContainer.purgeDirectoryFiles(
            directory = tempDir,
            modifiedBeforeMillis = null,
            protectedPaths = protectedPaths,
        )
        assertTrue(activeVideoStaging.exists())
    }

    @Test
    fun draftViewModelsRetainAcrossSameUserAndZeroSensitiveBytesOnLockOrLogout() {
        val secretBytes = byteArrayOf(11, 22, 33, 44, 55, 66)
        val reportVm = ReportFlowDraftViewModel()
        val stagedFromVault = StagedCaseEvidence(
            filename = "secret.jpg",
            mimeType = "image/jpeg",
            sha256Hash = "deadbeef",
            byteCount = secretBytes.size.toLong(),
            uploadBytes = secretBytes,
            blurredPreview = null,
            clearPreview = null,
            isVideo = false,
            isFromVault = true,
            isSensitiveUnder18 = false,
        )
        val draftState = reportVm.stateFor(userId = "student-1", draftId = "draft-1") {
            ReportFlowDraftState(
                initialStep = ReportStep.DETAILS,
                initialEmergencyFlow = false,
                initialIsWitness = false,
                initialCategory = CaseCategory.CYBERBULLYING,
                initialImminentDanger = false,
                initialDescription = "Private student report",
                initialLocation = "Hallway",
                initialStagedEvidence = stagedFromVault,
                initialAttachmentNote = "Sensitive note",
                initialSensitiveUnder18 = false,
            )
        }
        val reused = reportVm.stateFor(userId = "student-1", draftId = "draft-1") {
            fail("Should reuse draft state for same user and draftId")
            draftState
        }
        assertSame(draftState, reused)

        reportVm.wipeVaultPickedMedia()
        assertNull(draftState.stagedEvidenceState.value)
        assertArrayEquals(ByteArray(secretBytes.size), secretBytes)

        reportVm.clearAll()
        assertEquals("", draftState.descriptionState.value)
        assertEquals("", draftState.incidentLocationState.value)

        val wellnessVm = WellnessDraftHostViewModel()
        wellnessVm.syncSession(userId = "student-1", role = AppState.STUDENT_ROLE)
        wellnessVm.selectedMoodState.value = 2
        wellnessVm.selectedTagState.value = "stressed"
        wellnessVm.checkinNoteState.value = "Very private mental health note"
        wellnessVm.activeSheetState.value = ActiveWellnessSheet.WHO5
        assertFalse(wellnessVm.syncSession(userId = "student-1", role = AppState.STUDENT_ROLE))
        assertEquals("Very private mental health note", wellnessVm.checkinNoteState.value)
        assertEquals(ActiveWellnessSheet.WHO5, wellnessVm.activeSheetState.value)

        assertTrue(wellnessVm.syncSession(userId = "student-2", role = AppState.STUDENT_ROLE))
        assertNull(wellnessVm.selectedMoodState.value)
        assertEquals("", wellnessVm.checkinNoteState.value)
        assertNull(wellnessVm.activeSheetState.value)

        val who5Vm = Who5DraftViewModel()
        val who5State = who5Vm.stateFor("student-1")
        who5State.answersState.value = listOf(4, 3, 2, 1, 0)
        assertSame(who5State, who5Vm.stateFor("student-1"))
        who5Vm.clear()
        assertTrue(who5State.answersState.value.all { answer -> answer == null })

        val sheetHostVm = StudentSheetHostViewModel()
        sheetHostVm.syncForUser("student-1")
        val reportSheet = ActiveStudentSheet.Report(
            draft = CrossTabReportDraft(initialDescription = "draft"),
            openedFromHomeRoot = true,
        )
        sheetHostVm.activeSheetState.value = reportSheet
        sheetHostVm.syncForUser("student-1")
        assertSame(reportSheet, sheetHostVm.activeSheetState.value)
        sheetHostVm.syncForUser("student-2")
        assertNull(sheetHostVm.activeSheetState.value)
    }

    @Test
    fun notificationSoundUsesStableResourceNameUriAndLibvorbisOggAssets() {
        assertEquals(
            "android.resource://com.keben.app/raw/keben_notify",
            buildNotificationSoundUriString("com.keben.app"),
        )
        assertEquals("keben_messages_sound_v2", CHANNEL_MESSAGES_SOUND)

        val rawDirCandidates = listOf(
            File("src/main/res/raw"),
            File("app/src/main/res/raw"),
        )
        val rawDir = rawDirCandidates.firstOrNull { dir -> dir.isDirectory }
        assertNotNull("Expected res/raw directory to exist", rawDir)
        for (assetName in listOf("keben_notify.ogg", "keben_pop.ogg", "keben_send.ogg")) {
            val file = File(requireNotNull(rawDir), assetName)
            assertTrue("Missing raw audio asset $assetName", file.isFile)
            val bytes = file.readBytes()
            assertTrue(bytes.size > 100)
            val headerText = String(bytes.copyOfRange(0, minOf(bytes.size, 512)), Charsets.ISO_8859_1)
            assertTrue("$assetName must start with OggS", headerText.startsWith("OggS"))
            assertTrue("$assetName must contain Vorbis header", headerText.contains("vorbis"))
            assertFalse("$assetName must not use experimental Lavc encoder", headerText.contains("Lavc"))
        }
    }

    @Test
    fun vaultPinLockoutSurvivesRebootPlusClockJumpAndEnforcesPbkdf2Bounds() = runBlocking {
        val wallClock = AtomicLong(1_700_000_000_000L)
        val monoClock = AtomicLong(500_000L)
        val firstStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
            wallClockMillis = { wallClock.get() },
            monotonicClockMillis = { monoClock.get() },
        )
        firstStore.setupPinAndUnlock("2468")
        firstStore.lock()

        for (attempt in 1..8) {
            firstStore.unlockWithPin("0000")
            wallClock.addAndGet(950_000L)
            monoClock.addAndGet(950_000L)
        }
        val lockedResult = firstStore.unlockWithPin("0000")
        assertTrue(lockedResult is VaultUnlockResult.LockedOut)
        val initialRemaining = (lockedResult as VaultUnlockResult.LockedOut).remainingSeconds
        assertTrue("Expected 900s lockout tier, got $initialRemaining", initialRemaining >= 895)

        monoClock.set(5_000L)
        wallClock.addAndGet(2L * 3_600_000L)

        val rebootedStore = EvidenceVaultStore(
            rootDir = vaultRootDir,
            tempDir = tempDir,
            secureStore = secureStore,
            biometricsAvailable = { false },
            wallClockMillis = { wallClock.get() },
            monotonicClockMillis = { monoClock.get() },
        )
        val afterRebootAndJump = rebootedStore.unlockWithPin("2468")
        assertTrue("Reboot + wall-clock jump must NOT bypass lockout", afterRebootAndJump is VaultUnlockResult.LockedOut)
        val remainingAfterReboot = (afterRebootAndJump as VaultUnlockResult.LockedOut).remainingSeconds
        assertTrue("Downtime credit must be capped at 60s, got remaining=$remainingAfterReboot", remainingAfterReboot >= 830)

        val weakSalt = AesGcmCrypto.generateRandomBytes(16)
        val weakStoreDir = File(sandboxRoot, "weak-pin-vault")
        val weakSecureStore = Wave7MemoryKeyValueStore()
        val pinStore = EvidenceVaultStore(
            rootDir = weakStoreDir,
            tempDir = File(sandboxRoot, "weak-pin-temp"),
            secureStore = weakSecureStore,
            biometricsAvailable = { false },
        )

        val tooLowRecord = StoredPinRecord(
            algorithm = PinHashAlgorithm.PBKDF2_SHA256,
            salt = Base64.getEncoder().encodeToString(weakSalt),
            iterations = 500,
            digest = Base64.getEncoder().encodeToString(ByteArray(32) { 1 }),
        )
        weakSecureStore.saveItem(
            KeBenJson.encodeToString(StoredPinRecord.serializer(), tooLowRecord).toByteArray(Charsets.UTF_8),
            EvidenceVaultStore.KEYSTORE_SERVICE,
            EvidenceVaultStore.PIN_ACCOUNT_PREFIX,
        )
        assertEquals(VaultUnlockResult.CorruptedData, pinStore.unlockWithPin("2468"))

        val tooHighRecord = tooLowRecord.copy(iterations = Pbkdf2Crypto.MAX_ITERATIONS + 1)
        weakSecureStore.saveItem(
            KeBenJson.encodeToString(StoredPinRecord.serializer(), tooHighRecord).toByteArray(Charsets.UTF_8),
            EvidenceVaultStore.KEYSTORE_SERVICE,
            EvidenceVaultStore.PIN_ACCOUNT_PREFIX,
        )
        assertEquals(VaultUnlockResult.CorruptedData, pinStore.unlockWithPin("2468"))

        val upgradeableDigest = Pbkdf2Crypto.derivePbkdf2Sha256(
            pin = "2468",
            salt = weakSalt,
            iterations = Pbkdf2Crypto.MIN_ITERATIONS,
        )
        val upgradeableRecord = StoredPinRecord(
            algorithm = PinHashAlgorithm.PBKDF2_SHA256,
            salt = Base64.getEncoder().encodeToString(weakSalt),
            iterations = Pbkdf2Crypto.MIN_ITERATIONS,
            digest = Base64.getEncoder().encodeToString(upgradeableDigest),
        )
        weakSecureStore.saveItem(
            KeBenJson.encodeToString(StoredPinRecord.serializer(), upgradeableRecord).toByteArray(Charsets.UTF_8),
            EvidenceVaultStore.KEYSTORE_SERVICE,
            EvidenceVaultStore.PIN_ACCOUNT_PREFIX,
        )
        assertEquals(VaultUnlockResult.Unlocked, pinStore.unlockWithPin("2468"))
        val upgradedBytes = requireNotNull(
            weakSecureStore.loadItem(
                EvidenceVaultStore.KEYSTORE_SERVICE,
                EvidenceVaultStore.PIN_ACCOUNT_PREFIX,
            ),
        )
        val upgradedRecord = KeBenJson.decodeFromString(
            StoredPinRecord.serializer(),
            upgradedBytes.toString(Charsets.UTF_8),
        )
        assertEquals(210_000, upgradedRecord.iterations)
    }

    @Test
    fun staffExportsPurgeAndCsvFormulaInjectionEscapingWorkEndToEnd() {
        val exportsDir = File(sandboxRoot, "staff_exports").apply { mkdirs() }
        val csvFile = File(exportsDir, "KeBen-ThongKe-school-30ngay-20261219-ab12cd34.csv").apply {
            writeText("header\nvalue\n")
        }
        val pdfFile = File(exportsDir, "KeBen-ThongKe-school-30ngay-20261219-ef56ab78.pdf").apply {
            writeText("%PDF-1.4")
        }
        AppContainer.purgeDirectoryFiles(directory = exportsDir, modifiedBeforeMillis = null)
        assertFalse(csvFile.exists())
        assertFalse(pdfFile.exists())

        assertEquals("'=1+1", StaffPortalHelpers.sanitizeCsvCell("=1+1"))
        assertEquals("'+cmd", StaffPortalHelpers.sanitizeCsvCell("+cmd"))
        assertEquals("'-2+3", StaffPortalHelpers.sanitizeCsvCell("-2+3"))
        assertEquals("'@SUM(A1)", StaffPortalHelpers.sanitizeCsvCell("@SUM(A1)"))
        assertEquals("'|calc", StaffPortalHelpers.sanitizeCsvCell("|calc"))
        assertEquals("\"'\t=1+1\"", StaffPortalHelpers.sanitizeCsvCell("\t=1+1"))
        assertEquals("'\u200b=1+2", StaffPortalHelpers.sanitizeCsvCell("\u200b=1+2"))
        assertEquals("'\ufeff+1+2", StaffPortalHelpers.sanitizeCsvCell("\ufeff+1+2"))
        assertEquals("\"a;b\"", StaffPortalHelpers.sanitizeCsvCell("a;b"))
    }

    @Test
    fun oversizedPixelBombImageHeaderIsRejectedBeforePixelAllocation() = runBlocking {
        assertTrue(MediaBitmapSupport.isWithinSafeDecodeBounds(1200, 800))
        assertTrue(MediaBitmapSupport.isWithinSafeDecodeBounds(16_384, 3_906))
        assertFalse(MediaBitmapSupport.isWithinSafeDecodeBounds(16_385, 1))
        assertFalse(MediaBitmapSupport.isWithinSafeDecodeBounds(8_001, 8_001))
        assertFalse(MediaBitmapSupport.isWithinSafeDecodeBounds(65_535, 65_535))
        assertFalse(MediaBitmapSupport.isWithinSafeDecodeBounds(0, 100))

        val pixelBombPng = buildSyntheticPngHeader(width = 65_535, height = 65_535)
        assertEquals(65_535L to 65_535L, MediaBitmapSupport.probeHeaderDimensions(pixelBombPng))
        assertTrue(MediaBitmapSupport.hasRejectedOversizedHeaderDimensions(pixelBombPng))
        assertFalse(MediaBitmapSupport.isLikelyEncodedImage(pixelBombPng))
        assertNull(MediaBitmapSupport.decodeBoundedBitmap(pixelBombPng))
        assertNull(DefaultVaultImageProcessor().downscaleToJpeg(pixelBombPng, maxDimension = 420))

        val excessivePixelsPng = buildSyntheticPngHeader(width = 10_000, height = 10_000)
        assertTrue(MediaBitmapSupport.hasRejectedOversizedHeaderDimensions(excessivePixelsPng))

        try {
            CaseEvidenceSupport.stageImageBytes(
                rawBytes = pixelBombPng.copyOf(),
                rawSha256 = AesGcmCrypto.sha256Hex(pixelBombPng),
                suggestedMime = "image/png",
            )
            fail("Expected CaseEvidenceError.Unreadable for pixel-bomb PNG header")
        } catch (_: CaseEvidenceError.Unreadable) {
        }

        val validPng = buildSyntheticPngHeader(width = 1_200, height = 800)
        assertEquals(1_200L to 800L, MediaBitmapSupport.probeHeaderDimensions(validPng))
        assertFalse(MediaBitmapSupport.hasRejectedOversizedHeaderDimensions(validPng))
        assertTrue(MediaBitmapSupport.isLikelyEncodedImage(validPng))
    }

    private fun buildSyntheticPngHeader(width: Int, height: Int): ByteArray {
        val out = ByteArrayOutputStream()
        out.write(byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A))
        out.write(byteArrayOf(0x00, 0x00, 0x00, 0x0D))
        out.write("IHDR".toByteArray(Charsets.US_ASCII))
        out.write(
            byteArrayOf(
                ((width ushr 24) and 0xFF).toByte(),
                ((width ushr 16) and 0xFF).toByte(),
                ((width ushr 8) and 0xFF).toByte(),
                (width and 0xFF).toByte(),
                ((height ushr 24) and 0xFF).toByte(),
                ((height ushr 16) and 0xFF).toByte(),
                ((height ushr 8) and 0xFF).toByte(),
                (height and 0xFF).toByte(),
            ),
        )
        out.write(byteArrayOf(8, 6, 0, 0, 0))
        out.write(byteArrayOf(0, 0, 0, 0))
        return out.toByteArray()
    }

    private suspend fun assertThrowsCorruptedVault(block: suspend () -> Any?) {
        try {
            block()
            fail("Expected VaultError.CorruptedData")
        } catch (_: VaultError.CorruptedData) {
        }
    }

    private fun buildOrientationOneJpegWithGps(gpsText: String): ByteArray {
        val out = ByteArrayOutputStream()
        out.write(0xFF)
        out.write(0xD8)

        val exif = ByteArrayOutputStream()
        exif.write("Exif\u0000\u0000".toByteArray(Charsets.US_ASCII))
        exif.write(byteArrayOf(0x49, 0x49, 42, 0, 8, 0, 0, 0))
        exif.write(byteArrayOf(1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0))
        exif.write(gpsText.toByteArray(Charsets.US_ASCII))
        val exifBytes = exif.toByteArray()

        out.write(0xFF)
        out.write(0xE1)
        val exifLen = exifBytes.size + 2
        out.write((exifLen ushr 8) and 0xFF)
        out.write(exifLen and 0xFF)
        out.write(exifBytes)

        val sof0 = byteArrayOf(8, 0, 1, 0, 1, 1, 1, 0x11, 0)
        out.write(0xFF)
        out.write(0xC0)
        out.write(0)
        out.write(sof0.size + 2)
        out.write(sof0)

        val sos = byteArrayOf(1, 1, 0, 0, 63, 0)
        out.write(0xFF)
        out.write(0xDA)
        out.write(0)
        out.write(sos.size + 2)
        out.write(sos)
        out.write(byteArrayOf(0x7F, 0x00, 0x3F))
        out.write(0xFF)
        out.write(0xD9)
        return out.toByteArray()
    }
}
