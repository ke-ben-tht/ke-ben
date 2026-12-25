export interface PointerSamplePool {
    coordsX: Float32Array;
    coordsY: Float32Array;
    ages: Float32Array;
    head: number;
    count: number;
    capacity: number;
}

export function createPointerSamplePool(capacity: number): PointerSamplePool {
    return {
        coordsX: new Float32Array(capacity),
        coordsY: new Float32Array(capacity),
        ages: new Float32Array(capacity),
        head: 0,
        count: 0,
        capacity,
    };
}

export function pushPointerSampleFront(pool: PointerSamplePool, coordX: number, coordY: number): void {
    const nextHead = pool.head === 0 ? pool.capacity - 1 : pool.head - 1;
    pool.head = nextHead;
    pool.coordsX[nextHead] = coordX;
    pool.coordsY[nextHead] = coordY;
    pool.ages[nextHead] = 0;
    if (pool.count < pool.capacity) {
        pool.count += 1;
    }
}

export function getPointerHeadX(pool: PointerSamplePool): number {
    return pool.coordsX[pool.head];
}

export function getPointerHeadY(pool: PointerSamplePool): number {
    return pool.coordsY[pool.head];
}

export function getPointerHeadAge(pool: PointerSamplePool): number {
    return pool.ages[pool.head];
}

export function advancePointerSamples(
    pool: PointerSamplePool,
    buffer: Float32Array,
    deltaSeconds: number,
    lifetime: number,
    isClick: boolean,
): void {
    let activeCount = pool.count;
    if (activeCount === 0) {
        return;
    }
    const { coordsX, coordsY, ages, head, capacity } = pool;
    const inverseLifetime = 1 / lifetime;

    for (let index = 0; index < activeCount; index += 1) {
        let slot = head + index;
        if (slot >= capacity) {
            slot -= capacity;
        }
        ages[slot] += deltaSeconds;
    }

    while (activeCount > 0) {
        let tailSlot = head + activeCount - 1;
        if (tailSlot >= capacity) {
            tailSlot -= capacity;
        }
        if (ages[tailSlot] <= lifetime) {
            break;
        }
        activeCount -= 1;
    }

    pool.count = activeCount;

    for (let index = 0; index < activeCount; index += 1) {
        let slot = head + index;
        if (slot >= capacity) {
            slot -= capacity;
        }
        const age = ages[slot];
        const offset = index * 4;
        buffer[offset] = coordsX[slot];
        buffer[offset + 1] = coordsY[slot];
        if (isClick) {
            const remaining = 1 - age * inverseLifetime;
            const envelope = Math.min(1, age * 12.5) * remaining * remaining;
            buffer[offset + 2] = age;
            buffer[offset + 3] = envelope;
        } else {
            const remaining = 1 - age * inverseLifetime;
            buffer[offset + 2] = remaining * remaining;
            buffer[offset + 3] = 0;
        }
    }
}
