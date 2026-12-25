const SHA256_K = new Int32Array([
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]);

export const SHA256_STREAM_CHUNK_BYTES = 1024 * 1024;
export const SHA256_YIELD_SLICE_BYTES = 256 * 1024;

export async function readBlobBytes(blob: Blob): Promise<Uint8Array<ArrayBuffer>> {
    const buffer =
        typeof blob.arrayBuffer === 'function'
            ? await blob.arrayBuffer()
            : await new Promise<ArrayBuffer>((resolve, reject) => {
                  const reader = new FileReader();
                  reader.onload = () => resolve(reader.result as ArrayBuffer);
                  reader.onerror = () => reject(reader.error ?? new Error('Không đọc được tệp.'));
                  reader.readAsArrayBuffer(blob);
              });
    if (buffer instanceof ArrayBuffer) {
        return new Uint8Array(buffer);
    }
    const view = new Uint8Array(buffer);
    const copy = new Uint8Array(new ArrayBuffer(view.byteLength));
    copy.set(view);
    return copy;
}

export class Sha256Hasher {
    private h0 = 0x6a09e667 | 0;
    private h1 = 0xbb67ae85 | 0;
    private h2 = 0x3c6ef372 | 0;
    private h3 = 0xa54ff53a | 0;
    private h4 = 0x510e527f | 0;
    private h5 = 0x9b05688c | 0;
    private h6 = 0x1f83d9ab | 0;
    private h7 = 0x5be0cd19 | 0;
    private readonly block = new Uint8Array(64);
    private readonly blockView = new DataView(this.block.buffer);
    private readonly schedule = new Int32Array(64);
    private blockOffset = 0;
    private totalBytes = 0;

    private compress(data: Uint8Array, offset: number): void {
        const schedule = this.schedule;
        for (let index = 0; index < 16; index += 1) {
            const byteOffset = offset + (index << 2);
            schedule[index] =
                (data[byteOffset] << 24) |
                (data[byteOffset + 1] << 16) |
                (data[byteOffset + 2] << 8) |
                data[byteOffset + 3];
        }
        for (let index = 16; index < 64; index += 1) {
            const wordA = schedule[index - 15];
            const wordB = schedule[index - 2];
            const sigma0 =
                ((wordA >>> 7) | (wordA << 25)) ^
                ((wordA >>> 18) | (wordA << 14)) ^
                (wordA >>> 3);
            const sigma1 =
                ((wordB >>> 17) | (wordB << 15)) ^
                ((wordB >>> 19) | (wordB << 13)) ^
                (wordB >>> 10);
            schedule[index] = (schedule[index - 16] + sigma0 + schedule[index - 7] + sigma1) | 0;
        }

        let regA = this.h0 | 0;
        let regB = this.h1 | 0;
        let regC = this.h2 | 0;
        let regD = this.h3 | 0;
        let regE = this.h4 | 0;
        let regF = this.h5 | 0;
        let regG = this.h6 | 0;
        let regH = this.h7 | 0;

        for (let index = 0; index < 64; index += 1) {
            const sum1 =
                ((regE >>> 6) | (regE << 26)) ^
                ((regE >>> 11) | (regE << 21)) ^
                ((regE >>> 25) | (regE << 7));
            const choice = regG ^ (regE & (regF ^ regG));
            const temp1 = (regH + sum1 + choice + SHA256_K[index] + schedule[index]) | 0;
            const sum0 =
                ((regA >>> 2) | (regA << 30)) ^
                ((regA >>> 13) | (regA << 19)) ^
                ((regA >>> 22) | (regA << 10));
            const majority = (regA & regB) | (regC & (regA | regB));
            const temp2 = (sum0 + majority) | 0;

            regH = regG;
            regG = regF;
            regF = regE;
            regE = (regD + temp1) | 0;
            regD = regC;
            regC = regB;
            regB = regA;
            regA = (temp1 + temp2) | 0;
        }

        this.h0 = (this.h0 + regA) | 0;
        this.h1 = (this.h1 + regB) | 0;
        this.h2 = (this.h2 + regC) | 0;
        this.h3 = (this.h3 + regD) | 0;
        this.h4 = (this.h4 + regE) | 0;
        this.h5 = (this.h5 + regF) | 0;
        this.h6 = (this.h6 + regG) | 0;
        this.h7 = (this.h7 + regH) | 0;
    }

    update(chunk: Uint8Array): void {
        if (chunk.length === 0) {
            return;
        }
        this.totalBytes += chunk.length;
        let cursor = 0;

        if (this.blockOffset > 0) {
            const needed = 64 - this.blockOffset;
            if (chunk.length < needed) {
                this.block.set(chunk, this.blockOffset);
                this.blockOffset += chunk.length;
                return;
            }
            this.block.set(chunk.subarray(0, needed), this.blockOffset);
            this.compress(this.block, 0);
            this.blockOffset = 0;
            cursor = needed;
        }

        while (cursor + 64 <= chunk.length) {
            this.compress(chunk, cursor);
            cursor += 64;
        }

        if (cursor < chunk.length) {
            const remaining = chunk.subarray(cursor);
            this.block.set(remaining, 0);
            this.blockOffset = remaining.length;
        }
    }

    digest(): string {
        this.block[this.blockOffset] = 0x80;
        this.blockOffset += 1;

        if (this.blockOffset > 56) {
            this.block.fill(0, this.blockOffset, 64);
            this.compress(this.block, 0);
            this.blockOffset = 0;
        }

        this.block.fill(0, this.blockOffset, 56);
        const highBits = Math.floor(this.totalBytes / 0x20000000);
        const lowBits = (this.totalBytes << 3) >>> 0;
        this.blockView.setUint32(56, highBits, false);
        this.blockView.setUint32(60, lowBits, false);
        this.compress(this.block, 0);

        return [this.h0, this.h1, this.h2, this.h3, this.h4, this.h5, this.h6, this.h7]
            .map((word) => (word >>> 0).toString(16).padStart(8, '0'))
            .join('');
    }
}
