export interface SpringChannel {
    value: number;
    velocity: number;
    target: number;
}

export interface ShieldSvgElements {
    artwork: HTMLDivElement;
    body: SVGGElement;
    eyesMove: SVGGElement;
    eyesBlink: SVGGElement;
    eyesClosed: SVGGElement;
    smileMove: SVGGElement;
    smileScale: SVGGElement;
    mouth: SVGPathElement | null;
}

export interface ShieldRigPose {
    bodyX: number;
    bodyY: number;
    bodyRotation: number;
    bodyScale: number;
    eyeX: number;
    eyeY: number;
    smileX: number;
    smileY: number;
    smileScaleX: number;
    smileScaleY: number;
    eyesClosedAmount: number;
}

export interface ShieldRigTransitionOptions {
    bodyResponse?: number;
    bodyDamping?: number;
    eyeResponse?: number;
    eyeDamping?: number;
    smileResponse?: number;
    smileDamping?: number;
    eyesClosedResponse?: number;
    bodyYVelocityImpulse?: number;
}

export const NEUTRAL_SHIELD_POSE: Readonly<ShieldRigPose> = {
    bodyX: 0,
    bodyY: 0,
    bodyRotation: 0,
    bodyScale: 1,
    eyeX: 0,
    eyeY: 0,
    smileX: 0,
    smileY: 0,
    smileScaleX: 1,
    smileScaleY: 1,
    eyesClosedAmount: 0,
};

const BLINK_CLOSE_SECONDS = 0.055;
const BLINK_OPEN_SECONDS = 0.07;

export function createSpringChannel(initialValue: number): SpringChannel {
    return { value: initialValue, velocity: 0, target: initialValue };
}

export function stepSpring(
    channel: SpringChannel,
    response: number,
    dampingRatio: number,
    deltaSeconds: number,
    valueEpsilon: number,
    velocityEpsilon: number,
): boolean {
    const safeResponse = Math.max(1e-4, Number.isFinite(response) ? response : 0.35);
    const safeDamping = Math.max(0, Number.isFinite(dampingRatio) ? dampingRatio : 1);
    const safeDelta = Math.max(0, Number.isFinite(deltaSeconds) ? deltaSeconds : 0);
    const omega = (2 * Math.PI) / safeResponse;
    const displacement = channel.value - channel.target;
    const initialVelocity = channel.velocity;

    let nextValue: number;
    let nextVelocity: number;

    if (safeDamping < 1 - 1e-4) {
        const dampedOmega = omega * Math.sqrt(1 - safeDamping * safeDamping);
        const decay = Math.exp(-safeDamping * omega * safeDelta);
        const cosTerm = Math.cos(dampedOmega * safeDelta);
        const sinTerm = Math.sin(dampedOmega * safeDelta);
        const coeffA = displacement;
        const coeffB = (initialVelocity + safeDamping * omega * displacement) / dampedOmega;
        nextValue = channel.target + decay * (coeffA * cosTerm + coeffB * sinTerm);
        nextVelocity =
            decay *
            ((coeffB * dampedOmega - coeffA * safeDamping * omega) * cosTerm -
                (coeffA * dampedOmega + coeffB * safeDamping * omega) * sinTerm);
    } else if (safeDamping > 1 + 1e-4) {
        const gamma = omega * Math.sqrt(safeDamping * safeDamping - 1);
        const rootOne = -safeDamping * omega + gamma;
        const rootTwo = -safeDamping * omega - gamma;
        const coeffOne = (initialVelocity - rootTwo * displacement) / (2 * gamma);
        const coeffTwo = displacement - coeffOne;
        const expOne = Math.exp(rootOne * safeDelta);
        const expTwo = Math.exp(rootTwo * safeDelta);
        nextValue = channel.target + coeffOne * expOne + coeffTwo * expTwo;
        nextVelocity = coeffOne * rootOne * expOne + coeffTwo * rootTwo * expTwo;
    } else {
        const decay = Math.exp(-omega * safeDelta);
        const coeff = (initialVelocity + omega * displacement) * safeDelta;
        nextValue = channel.target + decay * (displacement + coeff);
        nextVelocity = decay * (initialVelocity - omega * coeff);
    }

    if (
        !Number.isFinite(nextValue) ||
        !Number.isFinite(nextVelocity) ||
        (Math.abs(channel.target - nextValue) <= valueEpsilon &&
            Math.abs(nextVelocity) <= velocityEpsilon)
    ) {
        channel.value = channel.target;
        channel.velocity = 0;
        return true;
    }

    channel.value = nextValue;
    channel.velocity = nextVelocity;
    return false;
}

export function smoothstepUnit(value: number): number {
    const clamped = Math.max(0, Math.min(1, value));
    return clamped * clamped * (3 - 2 * clamped);
}

export function blinkTotalSeconds(holdSeconds = 0.04): number {
    return BLINK_CLOSE_SECONDS + holdSeconds + BLINK_OPEN_SECONDS;
}

export function evaluateBlinkClosure(elapsedSeconds: number, holdSeconds = 0.04): number {
    if (elapsedSeconds < BLINK_CLOSE_SECONDS) {
        return smoothstepUnit(elapsedSeconds / BLINK_CLOSE_SECONDS);
    }
    const holdEnd = BLINK_CLOSE_SECONDS + holdSeconds;
    if (elapsedSeconds < holdEnd) {
        return 1;
    }
    return 1 - smoothstepUnit((elapsedSeconds - holdEnd) / BLINK_OPEN_SECONDS);
}

export function applyShieldBlinkStyles(
    eyesBlink: SVGGElement,
    eyesClosed: SVGGElement,
    closedFactor: number,
): void {
    const clamped = Math.max(0, Math.min(1, closedFactor));
    if (clamped <= 0.001) {
        eyesBlink.style.transform = '';
        eyesBlink.style.opacity = '1';
        eyesClosed.style.transform = '';
        eyesClosed.style.opacity = '0';
        return;
    }
    if (clamped >= 0.999) {
        eyesBlink.style.transform = 'scale(1.04, 0.12)';
        eyesBlink.style.opacity = '0';
        eyesClosed.style.transform = '';
        eyesClosed.style.opacity = '1';
        return;
    }
    const eyeScaleX = 1 + 0.04 * clamped;
    const eyeScaleY = 1 - 0.88 * clamped;
    const openOpacity = Math.max(0, 1 - clamped * 1.45);
    const closedOpacity = Math.max(0, Math.min(1, (clamped - 0.25) / 0.6));
    const closedScaleX = 0.94 + 0.06 * clamped;
    const closedScaleY = 0.5 + 0.5 * clamped;
    eyesBlink.style.transform = `scale(${eyeScaleX.toFixed(4)}, ${eyeScaleY.toFixed(4)})`;
    eyesBlink.style.opacity = openOpacity.toFixed(3);
    eyesClosed.style.transform = `scale(${closedScaleX.toFixed(4)}, ${closedScaleY.toFixed(4)})`;
    eyesClosed.style.opacity = closedOpacity.toFixed(3);
}

export function queryShieldSvgElements(artwork: HTMLDivElement): ShieldSvgElements | null {
    const body = artwork.querySelector<SVGGElement>('[data-shield-body]');
    const eyesMove = artwork.querySelector<SVGGElement>('[data-shield-eyes-move]');
    const eyesBlink = artwork.querySelector<SVGGElement>('[data-shield-eyes-blink]');
    const eyesClosed = artwork.querySelector<SVGGElement>('[data-shield-eyes-closed]');
    const smileMove = artwork.querySelector<SVGGElement>('[data-shield-smile-move]');
    const smileScale = artwork.querySelector<SVGGElement>('[data-shield-smile-scale]');
    if (!body || !eyesMove || !eyesBlink || !eyesClosed || !smileMove || !smileScale) {
        return null;
    }
    return {
        artwork,
        body,
        eyesMove,
        eyesBlink,
        eyesClosed,
        smileMove,
        smileScale,
        mouth: smileScale.querySelector<SVGPathElement>('[data-shield-mouth]'),
    };
}

export function runElementAnimation(
    element: Element | null,
    keyframes: Keyframe[],
    options: KeyframeAnimationOptions,
    bucket: Animation[],
): Animation | null {
    if (!element || typeof element.animate !== 'function') {
        return null;
    }
    const animation = element.animate(keyframes, options);
    bucket.push(animation);
    return animation;
}

export class ShieldSpringRig {
    readonly elements: ShieldSvgElements;
    private readonly bodyX = createSpringChannel(0);
    private readonly bodyY = createSpringChannel(0);
    private readonly bodyRotation = createSpringChannel(0);
    private readonly bodyScale = createSpringChannel(1);
    private readonly eyeX = createSpringChannel(0);
    private readonly eyeY = createSpringChannel(0);
    private readonly smileX = createSpringChannel(0);
    private readonly smileY = createSpringChannel(0);
    private readonly smileScaleX = createSpringChannel(1);
    private readonly smileScaleY = createSpringChannel(1);
    private readonly eyesClosedAmount = createSpringChannel(0);

    private bodyResponse = 0.28;
    private bodyDamping = 0.86;
    private eyeResponse = 0.24;
    private eyeDamping = 0.84;
    private smileResponse = 0.24;
    private smileDamping = 0.88;
    private eyesClosedResponse = 0.14;

    private blinkElapsed: number | null = null;
    private blinkHoldSeconds = 0.085;
    private rafId = 0;
    private lastTimestamp = 0;

    constructor(elements: ShieldSvgElements) {
        this.elements = elements;
    }

    isConnected(): boolean {
        return this.elements.body.isConnected || this.elements.artwork.contains(this.elements.body);
    }

    setTarget(
        partial: Partial<ShieldRigPose>,
        options?: ShieldRigTransitionOptions,
    ): void {
        if (partial.bodyX !== undefined) this.bodyX.target = partial.bodyX;
        if (partial.bodyY !== undefined) this.bodyY.target = partial.bodyY;
        if (partial.bodyRotation !== undefined) this.bodyRotation.target = partial.bodyRotation;
        if (partial.bodyScale !== undefined) this.bodyScale.target = partial.bodyScale;
        if (partial.eyeX !== undefined) this.eyeX.target = partial.eyeX;
        if (partial.eyeY !== undefined) this.eyeY.target = partial.eyeY;
        if (partial.smileX !== undefined) this.smileX.target = partial.smileX;
        if (partial.smileY !== undefined) this.smileY.target = partial.smileY;
        if (partial.smileScaleX !== undefined) this.smileScaleX.target = partial.smileScaleX;
        if (partial.smileScaleY !== undefined) this.smileScaleY.target = partial.smileScaleY;
        if (partial.eyesClosedAmount !== undefined) {
            this.eyesClosedAmount.target = partial.eyesClosedAmount;
        }

        this.bodyResponse = options?.bodyResponse ?? 0.28;
        this.bodyDamping = options?.bodyDamping ?? 0.86;
        this.eyeResponse = options?.eyeResponse ?? 0.24;
        this.eyeDamping = options?.eyeDamping ?? 0.84;
        this.smileResponse = options?.smileResponse ?? 0.24;
        this.smileDamping = options?.smileDamping ?? 0.88;
        this.eyesClosedResponse = options?.eyesClosedResponse ?? 0.14;

        if (options?.bodyYVelocityImpulse) {
            this.bodyY.velocity += options.bodyYVelocityImpulse;
        }

        this.ensureRunning();
    }

    triggerBlink(holdSeconds = 0.085): void {
        this.blinkHoldSeconds = holdSeconds;
        this.blinkElapsed = 0;
        this.ensureRunning();
    }

    snap(partial: Partial<ShieldRigPose> = NEUTRAL_SHIELD_POSE): void {
        this.stopLoop();
        this.blinkElapsed = null;

        const snapChannel = (channel: SpringChannel, value: number | undefined) => {
            if (value !== undefined) {
                channel.value = value;
                channel.target = value;
                channel.velocity = 0;
            }
        };

        snapChannel(this.bodyX, partial.bodyX);
        snapChannel(this.bodyY, partial.bodyY);
        snapChannel(this.bodyRotation, partial.bodyRotation);
        snapChannel(this.bodyScale, partial.bodyScale);
        snapChannel(this.eyeX, partial.eyeX);
        snapChannel(this.eyeY, partial.eyeY);
        snapChannel(this.smileX, partial.smileX);
        snapChannel(this.smileY, partial.smileY);
        snapChannel(this.smileScaleX, partial.smileScaleX);
        snapChannel(this.smileScaleY, partial.smileScaleY);
        snapChannel(this.eyesClosedAmount, partial.eyesClosedAmount);

        this.renderDom(0);
    }

    stopLoop(): void {
        if (this.rafId !== 0) {
            window.cancelAnimationFrame(this.rafId);
            this.rafId = 0;
        }
    }

    private ensureRunning(): void {
        if (this.rafId !== 0 || typeof window === 'undefined') {
            return;
        }
        this.lastTimestamp = performance.now();
        this.rafId = window.requestAnimationFrame(this.tick);
    }

    private readonly tick = (now: number) => {
        this.rafId = 0;
        if (!this.isConnected()) {
            return;
        }
        const previousTime = this.lastTimestamp || now;
        this.lastTimestamp = now;
        const deltaSeconds = Math.min(0.05, Math.max(0.001, (now - previousTime) / 1000));

        const settledBodyX = stepSpring(this.bodyX, this.bodyResponse, this.bodyDamping, deltaSeconds, 0.08, 0.8);
        const settledBodyY = stepSpring(this.bodyY, this.bodyResponse, this.bodyDamping, deltaSeconds, 0.08, 0.8);
        const settledBodyRot = stepSpring(this.bodyRotation, this.bodyResponse, this.bodyDamping, deltaSeconds, 0.02, 0.1);
        const settledBodyScale = stepSpring(this.bodyScale, this.bodyResponse, 0.92, deltaSeconds, 0.001, 0.01);
        const settledEyeX = stepSpring(this.eyeX, this.eyeResponse, this.eyeDamping, deltaSeconds, 0.08, 0.8);
        const settledEyeY = stepSpring(this.eyeY, this.eyeResponse, this.eyeDamping, deltaSeconds, 0.08, 0.8);
        const settledSmileX = stepSpring(this.smileX, this.smileResponse, this.smileDamping, deltaSeconds, 0.08, 0.8);
        const settledSmileY = stepSpring(this.smileY, this.smileResponse, this.smileDamping, deltaSeconds, 0.08, 0.8);
        const settledSmileScaleX = stepSpring(this.smileScaleX, this.smileResponse, this.smileDamping, deltaSeconds, 0.002, 0.01);
        const settledSmileScaleY = stepSpring(this.smileScaleY, this.smileResponse, this.smileDamping, deltaSeconds, 0.002, 0.01);
        const settledClosed = stepSpring(this.eyesClosedAmount, this.eyesClosedResponse, 1, deltaSeconds, 0.004, 0.02);

        let blinkClosure = 0;
        let blinkRunning = false;
        if (this.blinkElapsed !== null) {
            this.blinkElapsed += deltaSeconds;
            if (this.blinkElapsed >= blinkTotalSeconds(this.blinkHoldSeconds)) {
                this.blinkElapsed = null;
            } else {
                blinkRunning = true;
                blinkClosure = evaluateBlinkClosure(this.blinkElapsed, this.blinkHoldSeconds);
            }
        }

        this.renderDom(blinkClosure);

        const allSettled =
            settledBodyX &&
            settledBodyY &&
            settledBodyRot &&
            settledBodyScale &&
            settledEyeX &&
            settledEyeY &&
            settledSmileX &&
            settledSmileY &&
            settledSmileScaleX &&
            settledSmileScaleY &&
            settledClosed &&
            !blinkRunning;

        if (!allSettled) {
            this.rafId = window.requestAnimationFrame(this.tick);
        }
    };

    private renderDom(blinkClosure: number): void {
        const { body, eyesMove, eyesBlink, eyesClosed, smileMove, smileScale } = this.elements;

        const bx = this.bodyX.value;
        const by = this.bodyY.value;
        const rot = this.bodyRotation.value;
        const bscale = this.bodyScale.value;
        if (
            Math.abs(bx) < 0.01 &&
            Math.abs(by) < 0.01 &&
            Math.abs(rot) < 0.01 &&
            Math.abs(bscale - 1) < 0.001
        ) {
            body.style.transform = '';
        } else {
            const scalePart = Math.abs(bscale - 1) < 0.001 ? '' : ` scale(${bscale.toFixed(4)})`;
            body.style.transform =
                `translate3d(${bx.toFixed(2)}px, ${by.toFixed(2)}px, 0) rotate(${rot.toFixed(2)}deg)${scalePart}`;
        }

        const ex = this.eyeX.value;
        const ey = this.eyeY.value;
        eyesMove.style.transform =
            Math.abs(ex) < 0.01 && Math.abs(ey) < 0.01
                ? ''
                : `translate3d(${ex.toFixed(2)}px, ${ey.toFixed(2)}px, 0)`;

        const sx = this.smileX.value;
        const sy = this.smileY.value;
        smileMove.style.transform =
            Math.abs(sx) < 0.01 && Math.abs(sy) < 0.01
                ? ''
                : `translate3d(${sx.toFixed(2)}px, ${sy.toFixed(2)}px, 0)`;

        const ssx = this.smileScaleX.value;
        const ssy = this.smileScaleY.value;
        smileScale.style.transform =
            Math.abs(ssx - 1) < 0.001 && Math.abs(ssy - 1) < 0.001
                ? ''
                : `scale(${ssx.toFixed(4)}, ${ssy.toFixed(4)})`;

        const effectiveClosed = Math.max(this.eyesClosedAmount.value, blinkClosure);
        applyShieldBlinkStyles(eyesBlink, eyesClosed, effectiveClosed);
    }
}

const rigRegistry = new WeakMap<HTMLDivElement, ShieldSpringRig>();

export function getOrCreateShieldSpringRig(artwork: HTMLDivElement): ShieldSpringRig | null {
    const cached = rigRegistry.get(artwork);
    if (cached && cached.isConnected()) {
        return cached;
    }
    const elements = queryShieldSvgElements(artwork);
    if (!elements) {
        return null;
    }
    const rig = new ShieldSpringRig(elements);
    rigRegistry.set(artwork, rig);
    return rig;
}
