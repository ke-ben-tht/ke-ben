import { createRef } from 'react';
import { act, cleanup, render, renderHook } from '@testing-library/react';
import { gsap } from 'gsap';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { KeBenShieldStatic, useShieldIdle, useShieldReaction } from './KeBenShieldArtwork';
import { SHIELD_SMILE_PATH, shieldMouthPath } from './KeBenShieldStatic';

function mockMotion(allowed: boolean) {
    vi.stubGlobal('matchMedia', (media: string) => ({
        media,
        matches: media === (allowed ? '(prefers-reduced-motion: no-preference)' : '(prefers-reduced-motion: reduce)'),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        addListener: vi.fn(),
        removeListener: vi.fn(),
    }));
}

function setup() {
    const ref = createRef<HTMLDivElement>();
    const { container } = render(<KeBenShieldStatic ref={ref} />);
    const { result, unmount } = renderHook(() => useShieldReaction(ref));
    const node = (name: string) => container.querySelector<SVGGElement>(`[data-shield-${name}]`)!;
    const body = node('body');
    const smile = node('smile-scale');
    const mouth = smile.querySelector<SVGPathElement>('[data-shield-mouth]')!;
    return {
        ...result.current,
        ref,
        unmount,
        artwork: ref.current!,
        body,
        smile,
        mouth,
        open: node('eyes-blink'),
        closed: node('eyes-closed'),
        timeline: () => gsap.getTweensOf(body)[0].parent as gsap.core.Timeline,
    };
}

beforeEach(() => {
    vi.useFakeTimers();
    mockMotion(true);
});

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
});

describe('useShieldReaction', () => {
    it('nods twice with eyes closed, then opens them within 1.2 seconds', () => {
        const { play, body, closed, open, timeline } = setup();
        play('nod');
        expect(gsap.getTweensOf(body).filter((t) => Number(t.vars.y) > 0 && t.vars.rotation)).toHaveLength(2);
        expect(gsap.getTweensOf(closed)[0].vars.opacity).toBe(1);
        expect(gsap.getTweensOf(open).at(-1)?.vars.opacity).toBe(1);
        const nod = timeline();
        expect(nod.duration()).toBeLessThanOrEqual(1.2);
        nod.time(0.6);
        expect(closed.style.opacity).toBe('1');
        nod.progress(1);
        expect(open.style.opacity).toBe('1');
        expect(closed.style.opacity).toBe('0');
        expect(gsap.getTweensOf(body)).toHaveLength(0);
    });

    it('holds a soft tilt and a smaller smile for comfort, then settles', () => {
        const { play, body, smile, timeline } = setup();
        play('comfort');
        const [lean, settle] = gsap.getTweensOf(body);
        expect(lean.vars.rotation).toBeLessThan(0);
        expect(settle.startTime() - lean.endTime()).toBeCloseTo(0.8);
        expect(gsap.getTweensOf(smile)[0].vars.scaleX).toBeLessThan(1);
        timeline().progress(1);
        expect(gsap.getProperty(smile, 'scaleX')).toBe(1);
        expect(gsap.getProperty(body, 'rotation')).toBe(0);
    });

    it('breathes via compositor CSS class until stopped or unmounted without GSAP tweens', () => {
        const { play, stop, artwork, body, unmount } = setup();
        play('breathe');
        expect(artwork.classList.contains('shield-artwork--breathing')).toBe(true);
        expect(artwork.dataset.shieldReaction).toBe('breathe');
        expect(gsap.getTweensOf(body)).toHaveLength(0);
        stop();
        expect(artwork.classList.contains('shield-artwork--breathing')).toBe(false);
        expect(artwork.dataset.shieldReaction).toBeUndefined();
        play('breathe');
        expect(artwork.classList.contains('shield-artwork--breathing')).toBe(true);
        unmount();
        expect(artwork.classList.contains('shield-artwork--breathing')).toBe(false);
    });

    it('suspends an idle shield while breathing and resumes it on stop', () => {
        vi.spyOn(document, 'hasFocus').mockReturnValue(true);
        const { ref, play, stop, open } = setup();
        const idle = renderHook(() => useShieldIdle(ref));
        play('breathe');
        act(() => vi.advanceTimersByTime(6100));
        expect(gsap.getTweensOf(open)).toHaveLength(0);
        stop();
        act(() => vi.advanceTimersByTime(3800));
        expect(gsap.getTweensOf(open).length).toBeGreaterThan(0);
        idle.unmount();
        expect(gsap.getTweensOf(open)).toHaveLength(0);
    });

    it('morphs a single mouth path through five distinct curves and lifts on level five', () => {
        const { play, body, mouth, timeline } = setup();
        const paths = new Set<string>();
        for (const level of [1, 2, 3, 4, 5]) {
            play('mood', { level });
            const poses = gsap.getTweensOf(body);
            expect(Number(poses[0].vars.rotation) < 0).toBe(level <= 2);
            expect(poses.some((t) => Number(t.vars.y) < -20)).toBe(level === 5);
            timeline().time(0.4);
            const pathData = mouth.getAttribute('d') ?? '';
            expect(pathData).toMatch(/^M[\d.]+ [\d.]+ Q512 [\d.]+ [\d.]+ [\d.]+$/);
            paths.add(pathData);
        }
        expect(paths.size).toBe(5);
        timeline().progress(1);
        expect(mouth.getAttribute('d')).toBe(SHIELD_SMILE_PATH);
        expect(gsap.getTweensOf([body])).toHaveLength(0);
    });

    it('uses static poses only with reduced motion', () => {
        mockMotion(false);
        const { play, artwork, body, smile, open, closed, mouth } = setup();
        for (const kind of ['nod', 'comfort', 'breathe', 'mood'] as const) {
            play(kind, { level: 1 });
            expect(gsap.getTweensOf([body, smile, open, closed, mouth])).toHaveLength(0);
        }
        expect(artwork.classList.contains('shield-artwork--breathing')).toBe(false);
        expect(mouth.getAttribute('d')).toBe(shieldMouthPath(-0.95, 0.84));
    });
});
