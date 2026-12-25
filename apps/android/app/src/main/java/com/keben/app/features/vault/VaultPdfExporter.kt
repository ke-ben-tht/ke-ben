package com.keben.app.features.vault

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.RectF
import android.graphics.Typeface
import android.graphics.pdf.PdfDocument
import android.os.Build
import android.text.Layout
import android.text.StaticLayout
import android.text.TextPaint
import androidx.core.content.res.ResourcesCompat
import androidx.core.graphics.withTranslation
import com.keben.app.R
import com.keben.app.core.media.MediaBitmapSupport
import com.keben.app.core.models.CaseTextFormat
import com.keben.app.core.models.OccurredAtFormatter
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.OutputStream
import java.text.Normalizer
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.util.Locale
import kotlin.math.ceil
import kotlin.math.max
import kotlin.math.min
import kotlinx.coroutines.CancellationException

class VaultPdfExporter internal constructor(
    private val context: Context? = null,
    private val isAndroidRuntime: () -> Boolean = { Build.VERSION.SDK_INT > 0 },
) {
    constructor(context: Context? = null) : this(
        context = context,
        isAndroidRuntime = { Build.VERSION.SDK_INT > 0 },
    )

    fun exportPdfBytes(
        items: List<VaultItem>,
        exportInstant: Instant,
        preparedImages: Map<String, ByteArray>,
    ): ByteArray {
        val output = ByteArrayOutputStream()
        exportPdfToStream(
            items = items,
            exportInstant = exportInstant,
            imageProvider = { item -> preparedImages[item.id] },
            outputStream = output,
        )
        return output.toByteArray()
    }

    fun exportPdfToStream(
        items: List<VaultItem>,
        exportInstant: Instant,
        imageProvider: (VaultItem) -> ByteArray?,
        outputStream: OutputStream,
        bitmapProvider: ((VaultItem, Int, Int) -> Bitmap?)? = null,
    ) {
        require(items.isNotEmpty()) { "Chưa có bằng chứng nào để xuất PDF." }
        if (isAndroidRuntime()) {
            val rendered = renderWithAndroidPdfDocumentToStream(
                items = items,
                exportInstant = exportInstant,
                imageProvider = imageProvider,
                outputStream = outputStream,
                bitmapProvider = bitmapProvider,
            )
            if (!rendered) {
                throw IOException("Không thể tạo tệp PDF bằng chứng đầy đủ ảnh và tiếng Việt.")
            }
            outputStream.flush()
            return
        }
        renderDeterministicPdf14ToStream(
            items = items,
            exportInstant = exportInstant,
            imageProvider = imageProvider,
            outputStream = outputStream,
        )
        outputStream.flush()
    }

    private class HeaderValidatingOutputStream(
        private val delegate: OutputStream,
    ) : OutputStream() {
        private val capturedHeader = ByteArray(PDF_HEADER_PREFIX.size)
        private var headerLength = 0
        var bytesWritten: Long = 0L
            private set

        val hasValidPdfHeader: Boolean
            get() {
                if (headerLength < PDF_HEADER_PREFIX.size) {
                    return false
                }
                for (index in PDF_HEADER_PREFIX.indices) {
                    if (capturedHeader[index] != PDF_HEADER_PREFIX[index]) {
                        return false
                    }
                }
                return true
            }

        override fun write(value: Int) {
            if (headerLength < capturedHeader.size) {
                capturedHeader[headerLength] = value.toByte()
                headerLength += 1
            }
            bytesWritten += 1L
            delegate.write(value)
        }

        override fun write(buffer: ByteArray, offset: Int, length: Int) {
            if (length <= 0) {
                return
            }
            if (headerLength < capturedHeader.size) {
                val toCapture = min(capturedHeader.size - headerLength, length)
                System.arraycopy(buffer, offset, capturedHeader, headerLength, toCapture)
                headerLength += toCapture
            }
            bytesWritten += length.toLong()
            delegate.write(buffer, offset, length)
        }

        override fun flush() {
            delegate.flush()
        }
    }

    private fun renderWithAndroidPdfDocumentToStream(
        items: List<VaultItem>,
        exportInstant: Instant,
        imageProvider: (VaultItem) -> ByteArray?,
        outputStream: OutputStream,
        bitmapProvider: ((VaultItem, Int, Int) -> Bitmap?)? = null,
    ): Boolean {
        val document = try {
            PdfDocument()
        } catch (_: Throwable) {
            return false
        }

        val typefaces = loadTypefaces()
        val titlePaint = createTextPaint(sizePt = 20f, color = TITLE_COLOR, typeface = typefaces.bold)
        val sectionPaint = createTextPaint(sizePt = 14f, color = TITLE_COLOR, typeface = typefaces.semiBold)
        val bodyPaint = createTextPaint(sizePt = 11.5f, color = BODY_COLOR, typeface = typefaces.regular)
        val secondaryPaint = createTextPaint(sizePt = 11.5f, color = SECONDARY_COLOR, typeface = typefaces.regular)
        val boldBodyPaint = createTextPaint(sizePt = 11.5f, color = TITLE_COLOR, typeface = typefaces.semiBold)
        val hashPaint = createTextPaint(sizePt = 9.5f, color = SECONDARY_COLOR, typeface = typefaces.regular)
        val dividerPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = DIVIDER_COLOR
            strokeWidth = DIVIDER_STROKE_PT
            style = Paint.Style.STROKE
        }
        val bitmapPaint = Paint(Paint.ANTI_ALIAS_FLAG or Paint.FILTER_BITMAP_FLAG)

        var currentPage: PdfDocument.Page? = null
        var currentCanvas: Canvas? = null
        val activePageBitmaps = ArrayList<Bitmap>()
        var pageNumber = 0
        var cursorY = MARGIN_PT
        val validatingStream = HeaderValidatingOutputStream(outputStream)

        fun recycleActivePageBitmaps() {
            for (bitmap in activePageBitmaps) {
                if (!bitmap.isRecycled) {
                    bitmap.recycle()
                }
            }
            activePageBitmaps.clear()
        }

        fun finishActivePage() {
            val activePage = currentPage
            currentPage = null
            currentCanvas = null
            try {
                if (activePage != null) {
                    document.finishPage(activePage)
                }
            } finally {
                recycleActivePageBitmaps()
            }
        }

        fun startNewPage(): Boolean {
            finishActivePage()
            pageNumber += 1
            val pageInfo = PdfDocument.PageInfo.Builder(
                PAGE_WIDTH_PT,
                PAGE_HEIGHT_PT,
                pageNumber,
            ).create()
            val nextPage = document.startPage(pageInfo) ?: return false
            currentPage = nextPage
            val nextCanvas = nextPage.canvas ?: return false
            nextCanvas.drawColor(Color.WHITE)
            currentCanvas = nextCanvas
            cursorY = MARGIN_PT
            return true
        }

        fun ensureSpace(neededHeightPt: Float): Boolean {
            if (cursorY > MARGIN_PT && cursorY + neededHeightPt > BOTTOM_LIMIT_PT) {
                return startNewPage()
            }
            return currentCanvas != null
        }

        fun drawWrappedText(
            text: String,
            paint: TextPaint,
            spacingAfterPt: Float = 6f,
        ): Boolean {
            val layout = StaticLayout.Builder
                .obtain(text, 0, text.length, paint, CONTENT_WIDTH_INT)
                .setAlignment(Layout.Alignment.ALIGN_NORMAL)
                .setLineSpacing(LINE_SPACING_ADD_PT, 1f)
                .setIncludePad(false)
                .build()
            val heightPt = layout.height.toFloat()
            val maxPageContentHeightPt = BOTTOM_LIMIT_PT - MARGIN_PT
            if (heightPt <= maxPageContentHeightPt) {
                if (!ensureSpace(heightPt + spacingAfterPt)) {
                    return false
                }
                val canvas = currentCanvas ?: return false
                canvas.withTranslation(MARGIN_PT, cursorY) {
                    layout.draw(this)
                }
                cursorY += heightPt + spacingAfterPt
                return true
            }
            val lineCount = layout.lineCount
            var startLine = 0
            while (startLine < lineCount) {
                val availableHeight = BOTTOM_LIMIT_PT - cursorY
                if (availableHeight < layout.getLineBottom(startLine) - layout.getLineTop(startLine)) {
                    if (cursorY > MARGIN_PT) {
                        if (!startNewPage()) {
                            return false
                        }
                        continue
                    }
                }
                val startTop = layout.getLineTop(startLine)
                var endLine = startLine
                while (endLine < lineCount) {
                    val sliceHeight = (layout.getLineBottom(endLine) - startTop).toFloat()
                    if (endLine > startLine && cursorY + sliceHeight > BOTTOM_LIMIT_PT) {
                        break
                    }
                    endLine += 1
                }
                val sliceEndY = layout.getLineBottom(endLine - 1).toFloat()
                val sliceHeightPt = sliceEndY - startTop.toFloat()
                val canvas = currentCanvas ?: return false
                canvas.save()
                try {
                    canvas.translate(MARGIN_PT, cursorY - startTop.toFloat())
                    canvas.clipRect(0f, startTop.toFloat(), CONTENT_WIDTH_PT, sliceEndY)
                    layout.draw(canvas)
                } finally {
                    canvas.restore()
                }
                cursorY += sliceHeightPt
                startLine = endLine
                if (startLine < lineCount && !startNewPage()) {
                    return false
                }
            }
            cursorY += spacingAfterPt
            return true
        }

        fun drawDivider(spacingAfterPt: Float = 12f): Boolean {
            if (!ensureSpace(spacingAfterPt + 2f)) {
                return false
            }
            val canvas = currentCanvas ?: return false
            canvas.drawLine(
                MARGIN_PT,
                cursorY,
                MARGIN_PT + CONTENT_WIDTH_PT,
                cursorY,
                dividerPaint,
            )
            cursorY += spacingAfterPt
            return true
        }

        fun drawFittedBitmap(
            item: VaultItem,
            maxWidthPt: Float,
            maxHeightPt: Float,
        ): Boolean {
            val fittedMaxWidthPt = min(CONTENT_WIDTH_PT, maxWidthPt)
            val targetWidthPx = max(1, ceil(fittedMaxWidthPt * PDF_BITMAP_TARGET_DENSITY).toInt())
            val targetHeightPx = max(1, ceil(maxHeightPt * PDF_BITMAP_TARGET_DENSITY).toInt())
            val decodedBitmap = if (bitmapProvider != null) {
                bitmapProvider(item, targetWidthPx, targetHeightPx)
            } else {
                val imageBytes = imageProvider(item)?.takeIf { bytes -> bytes.isNotEmpty() }
                if (imageBytes != null) {
                    MediaBitmapSupport.decodeBitmapForPdf(
                        imageBytes = imageBytes,
                        targetWidthPx = targetWidthPx,
                        targetHeightPx = targetHeightPx,
                        preferRgb565ForJpeg = true,
                    )
                } else {
                    null
                }
            } ?: return true
            var handedOffToPage = false
            try {
                val bitmapWidth = decodedBitmap.width
                val bitmapHeight = decodedBitmap.height
                if (bitmapWidth <= 0 || bitmapHeight <= 0) {
                    return true
                }
                val fitted = fitDimensions(
                    sourceWidth = bitmapWidth.toFloat(),
                    sourceHeight = bitmapHeight.toFloat(),
                    maxWidth = fittedMaxWidthPt,
                    maxHeight = maxHeightPt,
                )
                if (!ensureSpace(fitted.second + IMAGE_BOTTOM_GUARD_PT)) {
                    return false
                }
                val canvas = currentCanvas ?: return false
                val targetRect = RectF(
                    MARGIN_PT,
                    cursorY,
                    MARGIN_PT + fitted.first,
                    cursorY + fitted.second,
                )
                canvas.drawBitmap(decodedBitmap, null, targetRect, bitmapPaint)
                activePageBitmaps.add(decodedBitmap)
                handedOffToPage = true
                cursorY += fitted.second + IMAGE_SPACING_AFTER_PT
                return true
            } finally {
                if (!handedOffToPage) {
                    decodedBitmap.recycle()
                }
            }
        }

        try {
            if (!startNewPage()) {
                return false
            }

            val formattedExportDate = formatPdfDate(exportInstant)
            val formattedExportIso = formatIsoDate(exportInstant)

            if (!drawWrappedText(PDF_TITLE, titlePaint, spacingAfterPt = 4f)) return false
            if (!drawWrappedText(
                    "Thời điểm xuất: $formattedExportDate ($formattedExportIso)",
                    secondaryPaint,
                    spacingAfterPt = 2f,
                )
            ) return false
            if (!drawWrappedText(
                    "Số lượng mục: ${items.size} · Mã băm SHA-256 dùng để đối chiếu tính toàn vẹn của tệp gốc.",
                    secondaryPaint,
                    spacingAfterPt = 12f,
                )
            ) return false
            if (!drawDivider(spacingAfterPt = 14f)) return false

            if (!drawWrappedText(SHA_SECTION_TITLE, sectionPaint, spacingAfterPt = 8f)) return false
            items.forEachIndexed { index, item ->
                val createdText = formatPdfDate(item.createdAtIso)
                if (!drawWrappedText(
                        "${index + 1}. ${item.filename} · $createdText",
                        boldBodyPaint,
                        spacingAfterPt = 2f,
                    )
                ) return false
                if (!drawWrappedText(
                        "SHA-256: ${item.sha256Hash}",
                        hashPaint,
                        spacingAfterPt = 8f,
                    )
                ) return false
            }

            if (!drawDivider(spacingAfterPt = 14f)) return false
            if (!drawWrappedText(DETAIL_SECTION_TITLE, sectionPaint, spacingAfterPt = 10f)) return false

            items.forEachIndexed { index, item ->
                if (!ensureSpace(ITEM_SECTION_MIN_SPACE_PT)) return false
                val createdText = formatPdfDate(item.createdAtIso)
                if (!drawWrappedText("Mục #${index + 1}: ${item.filename}", sectionPaint, spacingAfterPt = 4f)) return false
                if (!drawWrappedText("Thời gian lưu: $createdText", secondaryPaint, spacingAfterPt = 2f)) return false
                if (!drawWrappedText("Định dạng: ${item.mimeType}", secondaryPaint, spacingAfterPt = 2f)) return false
                if (item.who.isNotEmpty()) {
                    if (!drawWrappedText("Đối tượng liên quan: ${item.who}", bodyPaint, spacingAfterPt = 2f)) return false
                }
                if (item.platform.isNotEmpty()) {
                    if (!drawWrappedText("Nền tảng: ${item.platform}", bodyPaint, spacingAfterPt = 2f)) return false
                }
                if (item.occurredNote.isNotEmpty()) {
                    if (!drawWrappedText("Ghi chú diễn biến: ${item.occurredNote}", bodyPaint, spacingAfterPt = 4f)) return false
                }
                if (!drawWrappedText("SHA-256: ${item.sha256Hash}", hashPaint, spacingAfterPt = 8f)) return false

                if (item.isVideo) {
                    if (!drawWrappedText(
                            "Tệp video (${item.mimeType}) · Đối chiếu toàn vẹn qua mã băm SHA-256.",
                            secondaryPaint,
                            spacingAfterPt = 6f,
                        )
                    ) return false
                    if (!drawFittedBitmap(
                            item = item,
                            maxWidthPt = VIDEO_POSTER_MAX_WIDTH_PT,
                            maxHeightPt = VIDEO_POSTER_MAX_HEIGHT_PT,
                        )
                    ) return false
                } else {
                    if (!drawFittedBitmap(
                            item = item,
                            maxWidthPt = IMAGE_MAX_WIDTH_PT,
                            maxHeightPt = IMAGE_MAX_HEIGHT_PT,
                        )
                    ) return false
                }

                if (index < items.lastIndex) {
                    if (!drawDivider(spacingAfterPt = 14f)) return false
                }
            }

            currentPage?.let { activePage ->
                document.finishPage(activePage)
                currentPage = null
            }

            document.writeTo(validatingStream)
            validatingStream.flush()
            if (validatingStream.bytesWritten == 0L) {
                return false
            }
            if (!validatingStream.hasValidPdfHeader) {
                throw IOException("Invalid PDF header written by Android PdfDocument")
            }
            return true
        } catch (cancellation: CancellationException) {
            throw cancellation
        } catch (vaultError: VaultError) {
            throw vaultError
        } catch (ioError: IOException) {
            if (validatingStream.bytesWritten > 0L) {
                throw ioError
            }
            return false
        } catch (error: Throwable) {
            if (validatingStream.bytesWritten > 0L) {
                throw IOException("Failed while streaming PDF document", error)
            }
            return false
        } finally {
            try {
                finishActivePage()
            } catch (_: Throwable) {
            }
            recycleActivePageBitmaps()
            try {
                document.close()
            } catch (_: Throwable) {
            }
        }
    }

    private fun renderDeterministicPdf14ToStream(
        items: List<VaultItem>,
        exportInstant: Instant,
        imageProvider: (VaultItem) -> ByteArray?,
        outputStream: OutputStream,
    ) {
        val lines = buildDeterministicLines(
            items = items,
            exportInstant = exportInstant,
            imageProvider = imageProvider,
        )
        val pagesLines = paginateFallbackLines(lines)
        val pageCount = pagesLines.size
        val fontObjectId = 3
        val firstPageObjectId = 4

        val objects = mutableListOf<Pair<Int, ByteArray>>()
        val pageKidsRefs = (0 until pageCount).joinToString(" ") { pageIndex ->
            "${firstPageObjectId + pageIndex * 2} 0 R"
        }

        objects.add(
            1 to "<< /Type /Catalog /Pages 2 0 R >>".toByteArray(Charsets.UTF_8),
        )
        objects.add(
            2 to "<< /Type /Pages /Kids [$pageKidsRefs] /Count $pageCount >>".toByteArray(Charsets.UTF_8),
        )
        objects.add(
            fontObjectId to "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
                .toByteArray(Charsets.US_ASCII),
        )

        pagesLines.forEachIndexed { pageIndex, pageLines ->
            val pageObjectId = firstPageObjectId + pageIndex * 2
            val contentObjectId = pageObjectId + 1
            val streamBytes = buildPageContentStream(pageLines)
            val pageBody = buildString {
                append("<< /Type /Page /Parent 2 0 R ")
                append("/MediaBox [0 0 $PAGE_WIDTH_PT $PAGE_HEIGHT_PT] ")
                append("/Resources << /Font << /F1 $fontObjectId 0 R >> >> ")
                append("/Contents $contentObjectId 0 R >>")
            }
            val contentStreamObject = ByteArrayOutputStream().apply {
                write("<< /Length ${streamBytes.size} >>\nstream\n".toByteArray(Charsets.UTF_8))
                write(streamBytes)
                write("\nendstream".toByteArray(Charsets.UTF_8))
            }.toByteArray()

            objects.add(pageObjectId to pageBody.toByteArray(Charsets.UTF_8))
            objects.add(contentObjectId to contentStreamObject)
        }

        var writtenOffset = 0L
        fun writeTracked(bytes: ByteArray) {
            outputStream.write(bytes)
            writtenOffset += bytes.size.toLong()
        }

        writeTracked("%PDF-1.4\n".toByteArray(Charsets.US_ASCII))

        val offsets = LongArray(objects.size + 1)
        for ((objectId, bodyBytes) in objects) {
            offsets[objectId] = writtenOffset
            writeTracked("$objectId 0 obj\n".toByteArray(Charsets.US_ASCII))
            writeTracked(bodyBytes)
            writeTracked("\nendobj\n".toByteArray(Charsets.US_ASCII))
        }

        val xrefOffset = writtenOffset
        val totalObjects = objects.size + 1
        writeTracked("xref\n0 $totalObjects\n".toByteArray(Charsets.US_ASCII))
        writeTracked("0000000000 65535 f \n".toByteArray(Charsets.US_ASCII))
        for (objectId in 1 until totalObjects) {
            val formattedOffset = String.format(Locale.ROOT, "%010d", offsets[objectId])
            writeTracked("$formattedOffset 00000 n \n".toByteArray(Charsets.US_ASCII))
        }
        writeTracked(
            "trailer\n<< /Size $totalObjects /Root 1 0 R >>\nstartxref\n$xrefOffset\n%%EOF\n"
                .toByteArray(Charsets.US_ASCII),
        )
    }

    private fun buildDeterministicLines(
        items: List<VaultItem>,
        exportInstant: Instant,
        imageProvider: (VaultItem) -> ByteArray?,
    ): List<FallbackPdfLine> {
        val formattedExportDate = formatPdfDate(exportInstant)
        val formattedExportIso = formatIsoDate(exportInstant)
        val lines = mutableListOf<FallbackPdfLine>()

        lines.add(FallbackPdfLine(text = PDF_TITLE, fontSizePt = 20, spacingAfterPt = 6))
        lines.add(
            FallbackPdfLine(
                text = "Thời điểm xuất: $formattedExportDate ($formattedExportIso)",
                fontSizePt = 11,
                spacingAfterPt = 4,
            ),
        )
        lines.add(
            FallbackPdfLine(
                text = "Số lượng mục: ${items.size} · Mã băm SHA-256 dùng để đối chiếu tính toàn vẹn của tệp gốc.",
                fontSizePt = 11,
                spacingAfterPt = 12,
            ),
        )
        lines.add(FallbackPdfLine(text = SHA_SECTION_TITLE, fontSizePt = 14, spacingAfterPt = 8))

        items.forEachIndexed { index, item ->
            val createdText = formatPdfDate(item.createdAtIso)
            lines.add(
                FallbackPdfLine(
                    text = "${index + 1}. ${item.filename} · $createdText",
                    fontSizePt = 11,
                    spacingAfterPt = 3,
                ),
            )
            lines.add(
                FallbackPdfLine(
                    text = "SHA-256: ${item.sha256Hash}",
                    fontSizePt = 9,
                    spacingAfterPt = 8,
                ),
            )
        }

        lines.add(FallbackPdfLine(text = DETAIL_SECTION_TITLE, fontSizePt = 14, spacingAfterPt = 10))
        items.forEachIndexed { index, item ->
            val createdText = formatPdfDate(item.createdAtIso)
            lines.add(FallbackPdfLine(text = "Mục #${index + 1}: ${item.filename}", fontSizePt = 14, spacingAfterPt = 4))
            lines.add(FallbackPdfLine(text = "Thời gian lưu: $createdText", fontSizePt = 11, spacingAfterPt = 3))
            lines.add(FallbackPdfLine(text = "Định dạng: ${item.mimeType}", fontSizePt = 11, spacingAfterPt = 3))
            if (item.who.isNotEmpty()) {
                lines.add(FallbackPdfLine(text = "Đối tượng liên quan: ${item.who}", fontSizePt = 11, spacingAfterPt = 3))
            }
            if (item.platform.isNotEmpty()) {
                lines.add(FallbackPdfLine(text = "Nền tảng: ${item.platform}", fontSizePt = 11, spacingAfterPt = 3))
            }
            if (item.occurredNote.isNotEmpty()) {
                lines.add(FallbackPdfLine(text = "Ghi chú diễn biến: ${item.occurredNote}", fontSizePt = 11, spacingAfterPt = 4))
            }
            lines.add(FallbackPdfLine(text = "SHA-256: ${item.sha256Hash}", fontSizePt = 9, spacingAfterPt = 6))
            val hasMedia = imageProvider(item)?.isNotEmpty() == true
            if (item.isVideo) {
                lines.add(
                    FallbackPdfLine(
                        text = "Tệp video (${item.mimeType}) · Đối chiếu toàn vẹn qua mã băm SHA-256.",
                        fontSizePt = 11,
                        spacingAfterPt = 6,
                    ),
                )
                if (hasMedia) {
                    lines.add(
                        FallbackPdfLine(
                            text = "[Ảnh đại diện video ${VIDEO_POSTER_MAX_WIDTH_PT.toInt()}x${VIDEO_POSTER_MAX_HEIGHT_PT.toInt()} pt]",
                            fontSizePt = 9,
                            spacingAfterPt = 10,
                        ),
                    )
                }
            } else if (hasMedia) {
                lines.add(
                    FallbackPdfLine(
                        text = "[Ảnh bằng chứng ${IMAGE_MAX_WIDTH_PT.toInt()}x${IMAGE_MAX_HEIGHT_PT.toInt()} pt]",
                        fontSizePt = 9,
                        spacingAfterPt = 10,
                    ),
                )
            }
        }
        return lines
    }

    private fun paginateFallbackLines(lines: List<FallbackPdfLine>): List<List<FallbackPdfLine>> {
        val pages = mutableListOf<MutableList<FallbackPdfLine>>()
        var currentPage = mutableListOf<FallbackPdfLine>()
        var cursorY = MARGIN_PT
        for (line in lines) {
            val foldedText = foldVietnameseToAscii(line.text)
            val wrappedSegments = wrapFallbackText(foldedText, maxChars = FALLBACK_WRAP_CHARS)
            for ((segmentIndex, segment) in wrappedSegments.withIndex()) {
                val trailingSpacing = if (segmentIndex == wrappedSegments.lastIndex) line.spacingAfterPt else 2
                val lineAdvance = line.fontSizePt + trailingSpacing
                if (currentPage.isNotEmpty() && cursorY + lineAdvance > BOTTOM_LIMIT_PT) {
                    pages.add(currentPage)
                    currentPage = mutableListOf()
                    cursorY = MARGIN_PT
                }
                currentPage.add(
                    FallbackPdfLine(
                        text = segment,
                        fontSizePt = line.fontSizePt,
                        spacingAfterPt = trailingSpacing,
                    ),
                )
                cursorY += lineAdvance
            }
        }
        if (currentPage.isNotEmpty() || pages.isEmpty()) {
            pages.add(currentPage)
        }
        return pages
    }

    private fun buildPageContentStream(pageLines: List<FallbackPdfLine>): ByteArray {
        val builder = StringBuilder()
        var currentY = PAGE_HEIGHT_PT - MARGIN_PT.toInt()
        for (line in pageLines) {
            currentY -= line.fontSizePt
            val escaped = escapePdfLiteral(line.text)
            builder.append("BT /F1 ")
            builder.append(line.fontSizePt)
            builder.append(" Tf ")
            builder.append(MARGIN_PT.toInt())
            builder.append(' ')
            builder.append(currentY)
            builder.append(" Td (")
            builder.append(escaped)
            builder.append(") Tj ET\n")
            currentY -= line.spacingAfterPt
        }
        return builder.toString().toByteArray(Charsets.US_ASCII)
    }

    private fun wrapFallbackText(text: String, maxChars: Int): List<String> {
        if (text.length <= maxChars) {
            return listOf(text)
        }
        val chunks = mutableListOf<String>()
        var startIndex = 0
        while (startIndex < text.length) {
            val endIndex = min(startIndex + maxChars, text.length)
            chunks.add(text.substring(startIndex, endIndex))
            startIndex = endIndex
        }
        return chunks
    }

    private fun escapePdfLiteral(text: String): String {
        val asciiText = foldVietnameseToAscii(text)
        val builder = StringBuilder(asciiText.length + 8)
        for (character in asciiText) {
            when (character) {
                '\\' -> builder.append("\\\\")
                '(' -> builder.append("\\(")
                ')' -> builder.append("\\)")
                '\r', '\n' -> builder.append(' ')
                else -> builder.append(character)
            }
        }
        return builder.toString()
    }

    private fun loadTypefaces(): PdfTypefaces {
        val appContext = context?.applicationContext ?: context
            ?: return PdfTypefaces(regular = null, semiBold = null, bold = null)
        val regular = loadFontOrNull(appContext, R.font.google_sans_regular)
        val semiBold = loadFontOrNull(appContext, R.font.google_sans_semibold)
            ?: regular?.let { base -> Typeface.create(base, Typeface.BOLD) }
        val bold = loadFontOrNull(appContext, R.font.google_sans_bold)
            ?: regular?.let { base -> Typeface.create(base, Typeface.BOLD) }
        return PdfTypefaces(
            regular = regular,
            semiBold = semiBold,
            bold = bold,
        )
    }

    private fun loadFontOrNull(appContext: Context, fontResId: Int): Typeface? {
        return try {
            ResourcesCompat.getFont(appContext, fontResId)
        } catch (_: Throwable) {
            null
        }
    }

    private fun createTextPaint(
        sizePt: Float,
        color: Int,
        typeface: Typeface?,
    ): TextPaint {
        return TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
            textSize = sizePt
            this.color = color
            if (typeface != null) {
                this.typeface = typeface
            }
        }
    }

    private data class PdfTypefaces(
        val regular: Typeface?,
        val semiBold: Typeface?,
        val bold: Typeface?,
    )

    private data class FallbackPdfLine(
        val text: String,
        val fontSizePt: Int,
        val spacingAfterPt: Int,
    )

    companion object {
        const val PAGE_WIDTH_PT = 595
        const val PAGE_HEIGHT_PT = 842
        const val MARGIN_PT = 40f
        const val CONTENT_WIDTH_PT = PAGE_WIDTH_PT - MARGIN_PT * 2f
        const val BOTTOM_LIMIT_PT = PAGE_HEIGHT_PT - MARGIN_PT
        const val IMAGE_MAX_WIDTH_PT = 420f
        const val IMAGE_MAX_HEIGHT_PT = 280f
        const val VIDEO_POSTER_MAX_WIDTH_PT = 380f
        const val VIDEO_POSTER_MAX_HEIGHT_PT = 240f

        const val PDF_TITLE = "GÓI BẰNG CHỨNG KỀ BÊN"
        const val SHA_SECTION_TITLE = "DANH SÁCH MÃ BĂM SHA-256"
        const val DETAIL_SECTION_TITLE = "CHI TIẾT BẰNG CHỨNG"

        private const val CONTENT_WIDTH_INT = 515
        private const val DIVIDER_STROKE_PT = 0.75f
        private const val LINE_SPACING_ADD_PT = 2f
        private const val IMAGE_BOTTOM_GUARD_PT = 14f
        private const val IMAGE_SPACING_AFTER_PT = 12f
        private const val ITEM_SECTION_MIN_SPACE_PT = 120f
        private const val FALLBACK_WRAP_CHARS = 86
        private const val PDF_BITMAP_TARGET_DENSITY = 2f

        private val PDF_HEADER_PREFIX = "%PDF-".toByteArray(Charsets.US_ASCII)
        private const val TITLE_COLOR = 0xFF14141A.toInt()
        private const val BODY_COLOR = 0xFF26292E.toInt()
        private const val SECONDARY_COLOR = 0xFF5C616B.toInt()
        private const val DIVIDER_COLOR = 0xFFD1D4DB.toInt()

        private val vietnamZone: ZoneId = OccurredAtFormatter.vietnamZone
        private val vietnameseLocale: Locale = Locale.forLanguageTag("vi-VN")

        private val pdfDateFormatter: DateTimeFormatter =
            DateTimeFormatter.ofPattern("dd/MM/yyyy HH:mm:ss", vietnameseLocale)
                .withZone(vietnamZone)

        private val slugFormatter: DateTimeFormatter =
            DateTimeFormatter.ofPattern("yyyyMMdd-HHmmss", Locale.ROOT)
                .withZone(vietnamZone)

        fun formatPdfDate(instant: Instant): String {
            return pdfDateFormatter.format(instant)
        }

        fun formatPdfDate(isoTimestamp: String): String {
            val parsed = CaseTextFormat.parseTimestamp(isoTimestamp) ?: return isoTimestamp
            return pdfDateFormatter.format(parsed)
        }

        fun formatIsoDate(instant: Instant): String {
            return DateTimeFormatter.ISO_INSTANT.format(instant.truncatedTo(ChronoUnit.SECONDS))
        }

        fun formatFilenameSlug(instant: Instant): String {
            return slugFormatter.format(instant)
        }

        internal fun foldVietnameseToAscii(text: String): String {
            if (text.isEmpty()) {
                return ""
            }
            val preMapped = StringBuilder(text.length)
            for (character in text) {
                when (character) {
                    'đ' -> preMapped.append('d')
                    'Đ' -> preMapped.append('D')
                    '·' -> preMapped.append('-')
                    '—', '–' -> preMapped.append('-')
                    '…' -> preMapped.append("...")
                    '“', '”' -> preMapped.append('"')
                    '‘', '’' -> preMapped.append('\'')
                    else -> preMapped.append(character)
                }
            }
            val decomposed = Normalizer.normalize(preMapped.toString(), Normalizer.Form.NFD)
            val result = StringBuilder(decomposed.length)
            var index = 0
            while (index < decomposed.length) {
                val codePoint = decomposed.codePointAt(index)
                index += Character.charCount(codePoint)
                val charType = Character.getType(codePoint).toByte()
                if (
                    charType == Character.NON_SPACING_MARK ||
                    charType == Character.COMBINING_SPACING_MARK ||
                    charType == Character.ENCLOSING_MARK
                ) {
                    continue
                }
                when {
                    codePoint in 0x20..0x7E -> result.append(codePoint.toChar())
                    codePoint == '\t'.code || codePoint == '\r'.code || codePoint == '\n'.code ->
                        result.append(' ')
                    !Character.isISOControl(codePoint) -> result.append('?')
                }
            }
            return result.toString()
        }

        internal fun fitDimensions(
            sourceWidth: Float,
            sourceHeight: Float,
            maxWidth: Float,
            maxHeight: Float,
        ): Pair<Float, Float> {
            if (sourceWidth <= 0f || sourceHeight <= 0f) {
                return 0f to 0f
            }
            val aspect = sourceHeight / sourceWidth
            var targetWidth = maxWidth
            var targetHeight = targetWidth * aspect
            if (targetHeight > maxHeight) {
                targetHeight = maxHeight
                targetWidth = targetHeight / aspect
            }
            return targetWidth to targetHeight
        }

        internal fun computeBitmapSampleSize(
            sourceWidth: Int,
            sourceHeight: Int,
            targetWidth: Int,
            targetHeight: Int,
        ): Int {
            return MediaBitmapSupport.computeBitmapSampleSize(
                sourceWidth = sourceWidth,
                sourceHeight = sourceHeight,
                targetWidth = targetWidth,
                targetHeight = targetHeight,
            )
        }
    }
}
