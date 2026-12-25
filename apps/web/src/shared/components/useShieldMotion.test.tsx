import { createRef } from 'react';
import { act, cleanup, render, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useShieldIdle, useShieldLoginIntro, useShieldPasswordWatch } from './useShieldMotion';
import { useNativeShieldReaction } from './useNativeShieldReaction';
import { createSpringChannel, stepSpring } from './shieldSpringEngine';
import { KeBenShield, SHIELD_CALM_PATH, shieldMouthPath } from './KeBenShield';

interface StubMediaQuery {
    media: string;
    matches: boolean;
    addEventListener: ReturnType<typeof vi.fn>;
    removeEventListener: ReturnType<typeof vi.fn>;
    dispatchChange: (nextMatches: boolean) => void;
}

function stubMatchMedia(initial: Record<string, boolean>) {
    const queries = new Map<string, StubMediaQuery>();
    const getQuery = (media: string): StubMediaQuery => {
        const existing = queries.get(media);
        if (existing) {
            return existing;
        }
        const listeners = new Set<() => void>();
        const query: StubMediaQuery = {
            media,
            matches: Boolean(initial[media]),
            addEventListener: vi.fn((_event: string, listener: () => void) => {
                listeners.add(listener);
            }),
            removeEventListener: vi.fn((_event: string, listener: () => void) => {
                listeners.delete(listener);
            }),
            dispatchChange: (nextMatches: boolean) => {
                query.matches = nextMatches;
                for (const listener of listeners) {
                    listener();
                }
            },
        };
        queries.set(media, query);
        return query;
    };
    vi.stubGlobal('matchMedia', (media: string) => getQuery(media));
    return { getQuery };
}

beforeEach(() => {
    vi.useFakeTimers();
});

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
});

describe('Shield motion & native reaction invariants', () => {
    it('keeps the chosen expression when motion is reduced and clears a static mood on deselection', () => {
        const { getQuery } = stubMatchMedia({ '(prefers-reduced-motion: no-preference)': true });
        const motion = getQuery('(prefers-reduced-motion: no-preference)');
        const ref = createRef<HTMLDivElement>();
        const { container } = render(<KeBenShield ref={ref} mood="calm" />);
        const mouth = container.querySelector('[data-shield-mouth]')!;
        const { result } = renderHook(() => useNativeShieldReaction(ref));

        act(() => {
            result.current.play('mood', { level: 1 });
            vi.advanceTimersByTime(64);
            motion.dispatchChange(false);
            vi.advanceTimersByTime(1000);
        });
        expect(mouth.getAttribute('d')).toBe(shieldMouthPath(-0.95, 0.84));
        expect(ref.current?.dataset.shieldMoodLevel).toBe('1');

        act(() => result.current.play('mood', { level: null }));
        expect(mouth.getAttribute('d')).toBe(SHIELD_CALM_PATH);
        expect(ref.current?.dataset.shieldReaction).toBeUndefined();

        act(() => {
            result.current.play('mood', { level: 5 });
            motion.dispatchChange(true);
            result.current.play('mood', { level: null });
        });
        expect(mouth.getAttribute('d')).toBe(SHIELD_CALM_PATH);
    });

    it('cancels the login handoff and never hides the form again when motion preferences change', () => {
        const { getQuery } = stubMatchMedia({ '(prefers-reduced-motion: no-preference)': true });
        const motion = getQuery('(prefers-reduced-motion: no-preference)');
        const ref = createRef<HTMLDivElement>();
        const page = createRef<HTMLDivElement>();
        const { container } = render(
            <div ref={page}>
                <KeBenShield ref={ref} />
                <div data-login-reveal><input /></div>
            </div>,
        );
        const field = container.querySelector<HTMLElement>('[data-login-reveal]')!;
        const cancel = vi.fn();
        const animate = vi.fn(() => ({ cancel } as unknown as Animation));
        ref.current!.animate = field.animate = animate;
        const { result } = renderHook(() => useShieldLoginIntro(page, ref));
        expect(field.style.opacity).toBe('0');
        act(() => result.current.skipIntro());
        const activeCount = animate.mock.calls.length;
        act(() => motion.dispatchChange(false));
        expect(cancel).toHaveBeenCalledTimes(activeCount);
        expect(field.style.opacity).toBe('');
        act(() => motion.dispatchChange(true));
        expect(field.style.opacity).toBe('');
        expect(animate).toHaveBeenCalledTimes(activeCount);
    });

    it('does not leave closed-eye or tilted inline styles behind WAAPI nod and comfort animations', async () => {
        stubMatchMedia({
            '(prefers-reduced-motion: no-preference)': true,
            '(prefers-reduced-motion: reduce)': false,
        });

        const ref = createRef<HTMLDivElement>();
        const { container } = render(<KeBenShield ref={ref} />);
        const body = container.querySelector<SVGGElement>('[data-shield-body]')!;
        const smile = container.querySelector<SVGGElement>('[data-shield-smile-scale]')!;
        const openEyes = container.querySelector<SVGGElement>('[data-shield-eyes-blink]')!;
        const closedEyes = container.querySelector<SVGGElement>('[data-shield-eyes-closed]')!;

        const resolvers: Array<() => void> = [];
        const cancelSpy = vi.fn();
        for (const element of [body, smile, openEyes, closedEyes]) {
            element.animate = vi.fn(() => {
                let resolveFinished!: () => void;
                const finished = new Promise<Animation>((resolve) => {
                    resolveFinished = () => resolve({} as Animation);
                });
                resolvers.push(resolveFinished);
                return { finished, cancel: cancelSpy } as unknown as Animation;
            });
        }

        const { result, unmount } = renderHook(() => useNativeShieldReaction(ref));

        act(() => {
            result.current.play('nod');
        });
        expect(closedEyes.style.opacity).toBe('0');
        expect(openEyes.style.opacity).not.toBe('0');
        expect(ref.current?.dataset.shieldReaction).toBe('nod');

        await act(async () => {
            while (resolvers.length > 0) {
                resolvers.shift()?.();
            }
            await Promise.resolve();
        });
        expect(ref.current?.dataset.shieldReaction).toBeUndefined();

        act(() => {
            result.current.play('comfort');
        });
        expect(body.style.transform).toBe('');
        expect(smile.style.transform).toBe('');

        await act(async () => {
            while (resolvers.length > 0) {
                resolvers.shift()?.();
            }
            await Promise.resolve();
        });
        expect(ref.current?.dataset.shieldReaction).toBeUndefined();

        stubMatchMedia({
            '(prefers-reduced-motion: no-preference)': false,
            '(prefers-reduced-motion: reduce)': true,
        });
        act(() => {
            result.current.play('comfort');
        });
        expect(body.style.transform).toBe('rotate(-5deg)');
        expect(smile.style.transform).toBe('scale(0.76, 0.8)');

        act(() => {
            result.current.play('mood', { level: 1 });
        });
        expect(smile.querySelector('[data-shield-mouth]')?.getAttribute('d')).toBe(
            shieldMouthPath(-0.95, 0.84),
        );

        unmount();
    });

    it('resets shield to neutral when window blurs mid-blink on the 3rd idle cycle instead of freezing closed', () => {
        stubMatchMedia({
            '(prefers-reduced-motion: no-preference)': true,
            '(prefers-reduced-motion: reduce)': false,
            '(pointer: coarse)': false,
        });
        vi.spyOn(document, 'hasFocus').mockReturnValue(true);

        const ref = createRef<HTMLDivElement>();
        const { container } = render(<KeBenShield ref={ref} />);
        const openEyes = container.querySelector<SVGGElement>('[data-shield-eyes-blink]')!;
        const closedEyes = container.querySelector<SVGGElement>('[data-shield-eyes-closed]')!;
        const body = container.querySelector<SVGGElement>('[data-shield-body]')!;

        const idle = renderHook(() => useShieldIdle(ref));

        act(() => {
            vi.advanceTimersByTime(3800 + 2060);
        });
        expect(body.style.transform).toBe('');

        act(() => {
            vi.advanceTimersByTime(5200 + 2060);
        });
        expect(body.style.transform).toBe('');

        act(() => {
            vi.advanceTimersByTime(6000 + 80);
        });
        expect(Number(closedEyes.style.opacity)).toBeGreaterThan(0.8);

        act(() => {
            window.dispatchEvent(new Event('blur'));
        });
        expect(closedEyes.style.opacity).toBe('0');
        expect(openEyes.style.opacity).toBe('1');

        idle.unmount();
    });

    it('skips binding global hover pointer/scroll listeners on coarse-pointer or reduced-motion devices', () => {
        const addWindowListenerSpy = vi.spyOn(window, 'addEventListener');
        stubMatchMedia({
            '(prefers-reduced-motion: no-preference)': true,
            '(prefers-reduced-motion: reduce)': false,
            '(pointer: coarse)': true,
        });

        const ref = createRef<HTMLDivElement>();
        render(<KeBenShield ref={ref} />);
        const coarseIdle = renderHook(() => useShieldIdle(ref));

        const boundEvents = addWindowListenerSpy.mock.calls.map((call) => call[0]);
        expect(boundEvents).not.toContain('pointermove');
        expect(boundEvents).not.toContain('scroll');
        coarseIdle.unmount();
    });

    it('resets shy password pose immediately when reduced motion is enabled mid-typing', () => {
        const media = stubMatchMedia({
            '(prefers-reduced-motion: no-preference)': true,
            '(prefers-reduced-motion: reduce)': false,
        });

        const ref = createRef<HTMLDivElement>();
        const { container } = render(<KeBenShield ref={ref} />);
        const closedEyes = container.querySelector<SVGGElement>('[data-shield-eyes-closed]')!;
        const body = container.querySelector<SVGGElement>('[data-shield-body]')!;

        const hook = renderHook(
            ({ revealed }: { revealed: boolean }) =>
                useShieldPasswordWatch(ref, {
                    isFocused: true,
                    caretIndex: 4,
                    length: 4,
                    revealed,
                }),
            { initialProps: { revealed: false } },
        );

        act(() => {
            hook.rerender({ revealed: true });
        });
        act(() => {
            vi.advanceTimersByTime(700);
        });
        expect(closedEyes.style.opacity).toBe('1');
        expect(body.style.transform).toMatch(/rotate\(-?\d/);

        act(() => {
            media.getQuery('(prefers-reduced-motion: reduce)').matches = true;
            media.getQuery('(prefers-reduced-motion: no-preference)').dispatchChange(false);
        });

        expect(closedEyes.style.opacity).toBe('0');
        expect(body.style.transform).toBe('');

        hook.unmount();
    });

    it('preserves shy/peek spring targets when password focus pauses an active idle glance in LoginView hook order', () => {
        stubMatchMedia({
            '(prefers-reduced-motion: no-preference)': true,
            '(prefers-reduced-motion: reduce)': false,
        });

        const ref = createRef<HTMLDivElement>();
        const { container } = render(<KeBenShield ref={ref} />);
        const closedEyes = container.querySelector<SVGGElement>('[data-shield-eyes-closed]')!;

        const combined = renderHook(
            ({ isFocused, revealed }: { isFocused: boolean; revealed: boolean }) => {
                useShieldPasswordWatch(ref, {
                    isFocused,
                    caretIndex: 3,
                    length: 3,
                    revealed,
                });
                useShieldIdle(ref, isFocused);
            },
            { initialProps: { isFocused: false, revealed: false } },
        );

        act(() => {
            vi.advanceTimersByTime(4500);
        });

        act(() => {
            combined.rerender({ isFocused: true, revealed: true });
        });
        act(() => {
            vi.advanceTimersByTime(700);
        });

        expect(closedEyes.style.opacity).toBe('1');
        combined.unmount();
    });

    it('keeps shieldSpringEngine.stepSpring finite, bounded, and convergent across 500 seeded underdamped/critical/overdamped trials', () => {
        let seed = 13372026;
        const nextRandom = () => {
            seed = (seed + 0x6d2b79f5) >>> 0;
            let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
            t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
            return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
        };

        for (let trial = 0; trial < 500; trial += 1) {
            const response = 0.05 + nextRandom() * 1.95;
            const dampingRatio = 0.1 + nextRandom() * 1.7;
            const dt = 0.004 + nextRandom() * 0.04;
            const startValue = (nextRandom() - 0.5) * 400;
            const target = (nextRandom() - 0.5) * 400;
            const initialVelocity = (nextRandom() - 0.5) * 50_000;

            const channel = createSpringChannel(startValue);
            channel.target = target;
            channel.velocity = initialVelocity;

            let settled = false;
            const maxSteps = Math.ceil(65 / dt);
            for (let step = 0; step < maxSteps; step += 1) {
                settled = stepSpring(channel, response, dampingRatio, dt, 0.01, 0.05);
                if (!Number.isFinite(channel.value) || !Number.isFinite(channel.velocity)) {
                    expect.fail(
                        `non-finite spring state at trial=${trial} step=${step}: value=${channel.value} velocity=${channel.velocity}`,
                    );
                }
                if (settled) {
                    break;
                }
            }
            expect(settled).toBe(true);
            expect(channel.value).toBe(target);
            expect(channel.velocity).toBe(0);
        }

        const overdamped = createSpringChannel(0);
        overdamped.target = 100;
        overdamped.velocity = 0;
        for (let step = 0; step < 600; step += 1) {
            const done = stepSpring(overdamped, 0.3, 1.5, 0.016, 0.01, 0.05);
            if (overdamped.value < -1e-6 || overdamped.value > 100 + 1e-6) {
                expect.fail(`overdamped spring out of bounds at step=${step}: ${overdamped.value}`);
            }
            if (done) {
                break;
            }
        }
        expect(overdamped.value).toBe(100);
    });
});
