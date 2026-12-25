import { ATLAS_CELL_HEIGHT, ATLAS_LAYER_SIZE } from './shaders';

export interface CachedGlyphAtlasBitmap {
    data: Uint8Array;
    count: number;
}

const MAX_CACHED_ATLASES = 2;
const MAX_CACHED_COLORS = 32;
const FONT_SCALE = 0.68;
const DEFAULT_FONT = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace';

const parsedColorCache = new Map<string, readonly [number, number, number]>();
const oklabColorCache = new Map<string, readonly [number, number, number]>();
const glyphAtlasBitmapCache = new Map<string, CachedGlyphAtlasBitmap>();

function setBoundedEntry<V>(cache: Map<string, V>, key: string, value: V, limit: number): void {
    if (cache.size >= limit && !cache.has(key)) {
        const oldestKey = cache.keys().next().value;
        if (oldestKey !== undefined) {
            cache.delete(oldestKey);
        }
    }
    cache.set(key, value);
}

function toLinearChannel(channel: number): number {
    return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
}

export function rgbToOklab([red, green, blue]: readonly [number, number, number]): readonly [number, number, number] {
    const cacheKey = `${red},${green},${blue}`;
    const cached = oklabColorCache.get(cacheKey);
    if (cached) {
        return cached;
    }
    const linearRed = toLinearChannel(red);
    const linearGreen = toLinearChannel(green);
    const linearBlue = toLinearChannel(blue);
    const longCone = Math.cbrt(0.4122214708 * linearRed + 0.5363325363 * linearGreen + 0.0514459929 * linearBlue);
    const mediumCone = Math.cbrt(0.2119034982 * linearRed + 0.6806995451 * linearGreen + 0.1073969566 * linearBlue);
    const shortCone = Math.cbrt(0.0883024619 * linearRed + 0.2817188376 * linearGreen + 0.6299787005 * linearBlue);
    const result: readonly [number, number, number] = [
        0.2104542553 * longCone + 0.793617785 * mediumCone - 0.0040720468 * shortCone,
        1.9779984951 * longCone - 2.428592205 * mediumCone + 0.4505937099 * shortCone,
        0.0259040371 * longCone + 0.7827717662 * mediumCone - 0.808675766 * shortCone,
    ];
    setBoundedEntry(oklabColorCache, cacheKey, result, MAX_CACHED_COLORS);
    return result;
}

export function parseHexColor(rawColor: string): readonly [number, number, number] {
    const cached = parsedColorCache.get(rawColor);
    if (cached) {
        return cached;
    }
    const trimmed = rawColor.trim();
    let parsed: [number, number, number] = [0, 0, 0];
    if (trimmed.startsWith('#')) {
        const hex = trimmed.slice(1);
        if (hex.length === 3 && /^[0-9a-fA-F]{3}$/.test(hex)) {
            parsed = [
                parseInt(hex[0] + hex[0], 16) / 255,
                parseInt(hex[1] + hex[1], 16) / 255,
                parseInt(hex[2] + hex[2], 16) / 255,
            ];
        } else if (hex.length === 6 && /^[0-9a-fA-F]{6}$/.test(hex)) {
            parsed = [
                parseInt(hex.slice(0, 2), 16) / 255,
                parseInt(hex.slice(2, 4), 16) / 255,
                parseInt(hex.slice(4, 6), 16) / 255,
            ];
        }
    }
    setBoundedEntry(parsedColorCache, rawColor, parsed, MAX_CACHED_COLORS);
    return parsed;
}

export function rasterizeGlyphAtlasBitmap(characters: string): CachedGlyphAtlasBitmap | null {
    const cached = glyphAtlasBitmapCache.get(characters);
    if (cached) {
        return cached;
    }
    const glyphs = [...new Set([...characters].filter((character) => character !== '\n' && character !== '\r'))];
    if (!glyphs.length) {
        glyphs.push('0', '1');
    }
    const scratchCanvas = document.createElement('canvas');
    scratchCanvas.width = ATLAS_LAYER_SIZE;
    scratchCanvas.height = ATLAS_LAYER_SIZE;
    const context = scratchCanvas.getContext('2d', { willReadFrequently: true });
    if (!context) {
        scratchCanvas.width = 0;
        scratchCanvas.height = 0;
        return null;
    }

    const font = `300 ${Math.round(ATLAS_CELL_HEIGHT * FONT_SCALE)}px ${DEFAULT_FONT}`;
    const layerPixels = ATLAS_LAYER_SIZE * ATLAS_LAYER_SIZE;
    const atlasData = new Uint8Array(layerPixels * glyphs.length);

    context.font = font;
    context.textAlign = 'center';
    context.textBaseline = 'middle';
    glyphs.forEach((glyph, index) => {
        context.fillStyle = '#000';
        context.fillRect(0, 0, ATLAS_LAYER_SIZE, ATLAS_LAYER_SIZE);
        context.fillStyle = '#fff';
        context.fillText(glyph, ATLAS_LAYER_SIZE / 2, ATLAS_LAYER_SIZE / 2 + 1);
        const pixels = context.getImageData(0, 0, ATLAS_LAYER_SIZE, ATLAS_LAYER_SIZE).data;
        const layerOffset = index * layerPixels;
        for (let pixelIndex = 0; pixelIndex < layerPixels; pixelIndex += 1) {
            atlasData[layerOffset + pixelIndex] = pixels[pixelIndex * 4];
        }
    });

    scratchCanvas.width = 0;
    scratchCanvas.height = 0;

    const entry: CachedGlyphAtlasBitmap = {
        data: atlasData,
        count: glyphs.length,
    };
    setBoundedEntry(glyphAtlasBitmapCache, characters, entry, MAX_CACHED_ATLASES);
    return entry;
}
