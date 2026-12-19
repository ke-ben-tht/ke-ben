import { SHA256_STREAM_CHUNK_BYTES, Sha256Hasher, readBlobBytes } from './sha256Core';

export interface Sha256WorkerRequest {
    blob: Blob;
}

export type Sha256WorkerResponse =
    | { type: 'result'; digest: string }
    | { type: 'error'; message: string };

interface WorkerScopeLike {
    addEventListener(
        type: 'message',
        listener: (event: MessageEvent<Sha256WorkerRequest>) => void,
    ): void;
    postMessage(message: Sha256WorkerResponse): void;
}

const workerScope = self as unknown as WorkerScopeLike;

workerScope.addEventListener('message', (event: MessageEvent<Sha256WorkerRequest>) => {
    const { blob } = event.data;
    void (async () => {
        try {
            const hasher = new Sha256Hasher();
            if (typeof blob.slice !== 'function' || blob.size <= SHA256_STREAM_CHUNK_BYTES) {
                hasher.update(await readBlobBytes(blob));
            } else {
                for (let offset = 0; offset < blob.size; offset += SHA256_STREAM_CHUNK_BYTES) {
                    const end = Math.min(offset + SHA256_STREAM_CHUNK_BYTES, blob.size);
                    hasher.update(await readBlobBytes(blob.slice(offset, end)));
                }
            }
            workerScope.postMessage({ type: 'result', digest: hasher.digest() });
        } catch (error) {
            workerScope.postMessage({
                type: 'error',
                message: error instanceof Error && error.message ? error.message : 'Không đọc được tệp.',
            });
        }
    })();
});
