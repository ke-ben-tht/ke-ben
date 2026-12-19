export interface PointerSample {
    coordX: number;
    coordY: number;
    age: number;
}

export interface PointerSamplePool {
    items: PointerSample[];
    count: number;
    capacity: number;
}

export function createPointerSamplePool(capacity: number): PointerSamplePool {
    const items: PointerSample[] = [];
    for (let index = 0; index < capacity; index += 1) {
        items.push({ coordX: 0, coordY: 0, age: 0 });
    }
    return { items, count: 0, capacity };
}

export function pushPointerSampleFront(pool: PointerSamplePool, coordX: number, coordY: number): void {
    const nextCount = Math.min(pool.count + 1, pool.capacity);
    for (let index = nextCount - 1; index > 0; index -= 1) {
        const targetSample = pool.items[index];
        const previousSample = pool.items[index - 1];
        targetSample.coordX = previousSample.coordX;
        targetSample.coordY = previousSample.coordY;
        targetSample.age = previousSample.age;
    }
    const head = pool.items[0];
    head.coordX = coordX;
    head.coordY = coordY;
    head.age = 0;
    pool.count = nextCount;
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
    const items = pool.items;
    for (let index = 0; index < activeCount; index += 1) {
        items[index].age += deltaSeconds;
    }
    while (activeCount > 0 && items[activeCount - 1].age > lifetime) {
        activeCount -= 1;
    }
    pool.count = activeCount;
    for (let index = 0; index < activeCount; index += 1) {
        const sample = items[index];
        const offset = index * 4;
        buffer[offset] = sample.coordX;
        buffer[offset + 1] = sample.coordY;
        if (isClick) {
            const progress = sample.age / lifetime;
            const envelope = Math.min(1, sample.age / 0.08) * (1 - progress) * (1 - progress);
            buffer[offset + 2] = sample.age;
            buffer[offset + 3] = envelope;
        } else {
            const remaining = 1 - sample.age / lifetime;
            buffer[offset + 2] = remaining * remaining;
            buffer[offset + 3] = 0;
        }
    }
}
