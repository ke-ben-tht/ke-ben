package com.keben.app.core.security

import java.io.IOException
import java.io.OutputStream
import java.util.Arrays
import kotlin.math.max
import kotlin.math.min

class ZeroableByteArrayOutputStream(
    initialCapacity: Int = DEFAULT_INITIAL_CAPACITY,
    private val maxBytes: Int = Int.MAX_VALUE,
    private val onOverflow: () -> Throwable = {
        IOException("Buffer exceeds maximum allowed size of $maxBytes bytes")
    },
) : OutputStream() {
    private var buffer: ByteArray
    private var count: Int = 0
    private var closed: Boolean = false

    init {
        require(initialCapacity >= 0) { "initialCapacity must be non-negative" }
        require(maxBytes >= 0) { "maxBytes must be non-negative" }
        buffer = ByteArray(min(initialCapacity, maxBytes))
    }

    val size: Int
        get() = count

    internal val backingBuffer: ByteArray
        get() = buffer

    fun rawBuffer(): ByteArray = buffer

    fun rawCount(): Int = count

    override fun write(value: Int) {
        check(!closed) { "Stream is closed" }
        ensureCapacity(1)
        buffer[count] = value.toByte()
        count += 1
    }

    override fun write(source: ByteArray, offset: Int, length: Int) {
        check(!closed) { "Stream is closed" }
        if (offset < 0 || length < 0 || offset > source.size - length) {
            throw IndexOutOfBoundsException()
        }
        if (length == 0) {
            return
        }
        ensureCapacity(length)
        System.arraycopy(source, offset, buffer, count, length)
        count += length
    }

    fun toByteArrayAndRelease(): ByteArray {
        check(!closed) { "Stream is closed" }
        closed = true
        val currentBuffer = buffer
        val currentCount = count
        buffer = EMPTY_BUFFER
        count = 0
        if (currentCount == 0) {
            if (currentBuffer.isNotEmpty()) {
                Arrays.fill(currentBuffer, 0.toByte())
            }
            return ByteArray(0)
        }
        if (currentCount == currentBuffer.size) {
            return currentBuffer
        }
        return try {
            val exactCopy = ByteArray(currentCount)
            System.arraycopy(currentBuffer, 0, exactCopy, 0, currentCount)
            exactCopy
        } finally {
            Arrays.fill(currentBuffer, 0.toByte())
        }
    }

    fun toExactByteArrayAndZero(): ByteArray {
        check(!closed) { "Stream is closed" }
        val currentCount = count
        if (currentCount == 0) {
            return ByteArray(0)
        }
        return try {
            val exactCopy = ByteArray(currentCount)
            System.arraycopy(buffer, 0, exactCopy, 0, currentCount)
            exactCopy
        } finally {
            Arrays.fill(buffer, 0, currentCount, 0.toByte())
            count = 0
        }
    }

    fun zeroAndReset() {
        check(!closed) { "Stream is closed" }
        if (count > 0) {
            Arrays.fill(buffer, 0, count, 0.toByte())
            count = 0
        }
    }

    override fun close() {
        val currentBuffer = buffer
        if (currentBuffer.isNotEmpty()) {
            Arrays.fill(currentBuffer, 0.toByte())
        }
        buffer = EMPTY_BUFFER
        count = 0
        closed = true
    }

    private fun ensureCapacity(additionalBytes: Int) {
        if (additionalBytes > maxBytes - count) {
            throw onOverflow()
        }
        val requiredCapacity = count + additionalBytes
        if (requiredCapacity <= buffer.size) {
            return
        }
        val doubled = when {
            buffer.size == 0 -> requiredCapacity
            buffer.size > maxBytes / 2 -> maxBytes
            else -> buffer.size * 2
        }
        val nextCapacity = min(maxBytes, max(doubled, requiredCapacity))
        val previousBuffer = buffer
        val nextBuffer = ByteArray(nextCapacity)
        if (count > 0) {
            System.arraycopy(previousBuffer, 0, nextBuffer, 0, count)
        }
        if (previousBuffer.isNotEmpty()) {
            Arrays.fill(previousBuffer, 0.toByte())
        }
        buffer = nextBuffer
    }

    companion object {
        const val DEFAULT_INITIAL_CAPACITY: Int = 64 * 1024
        private val EMPTY_BUFFER: ByteArray = ByteArray(0)
    }
}
