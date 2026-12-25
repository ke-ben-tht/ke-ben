import '@testing-library/jest-dom/vitest';
import { act, cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { StrandsOrb } from './StrandsOrb';

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
});

function setupOrbRenderer() {
    vi.useFakeTimers();
    const motion = Object.assign(new EventTarget(), { matches: true });
    vi.stubGlobal('matchMedia', () => motion);
    vi.stubGlobal('WebGL2RenderingContext', class {});
    const params = new Map<string, number[]>();
    const noop = () => {};
    const gl = {
        createShader: () => ({}),
        shaderSource: noop,
        compileShader: noop,
        getShaderParameter: () => true,
        deleteShader: noop,
        createProgram: () => ({}),
        attachShader: noop,
        bindAttribLocation: noop,
        linkProgram: noop,
        getProgramParameter: () => true,
        createBuffer: () => ({}),
        bindBuffer: noop,
        bufferData: noop,
        enableVertexAttribArray: noop,
        vertexAttribPointer: noop,
        useProgram: noop,
        getUniformLocation: (_: unknown, name: string) => name,
        uniform3fv: noop,
        uniform4f: (name: string, ...data: number[]) => params.set(name, data),
        uniform2f: noop,
        viewport: noop,
        disable: noop,
        clearColor: noop,
        clear: noop,
        drawArrays: vi.fn(),
        deleteProgram: noop,
        deleteBuffer: noop,
        getExtension: () => null,
    };
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(gl as unknown as WebGL2RenderingContext);
    const frame = () => act(() => vi.advanceTimersToNextFrame());
    return { motion, params, draw: gl.drawArrays, frame };
}

describe('StrandsOrb', () => {
    it('draws one settled frame per reduced-motion phase and resumes without a second intro', () => {
        const { motion, params, draw, frame } = setupOrbRenderer();
        const { rerender } = render(<StrandsOrb energy={0.44} />);
        frame();
        expect(params.get('uParams0')?.[0]).toBeCloseTo(0.4368);
        expect(params.get('uParams0')?.[2]).toBe(1);
        rerender(<StrandsOrb energy={0.88} spread={1.14} waviness={1.24} pulseNonce={1} />);
        frame();
        expect(params.get('uParams5')?.[3]).toBe(1.24);
        expect(params.get('uParams3')?.[1]).toBeCloseTo(1.14 * (1 + 0.16 * (0.88 - 0.65) / 0.35));
        frame();
        expect(draw).toHaveBeenCalledTimes(2);
        motion.matches = false;
        motion.dispatchEvent(new Event('change'));
        frame();
        expect(params.get('uParams0')?.[2]).toBe(1);
        frame();
        expect(draw).toHaveBeenCalledTimes(4);
    });

    it('keeps the fallback visible until the restored context can draw again', () => {
        const { frame, draw } = setupOrbRenderer();
        const { container } = render(<StrandsOrb />);
        frame();
        const orb = container.firstElementChild!;
        const canvas = orb.querySelector('canvas')!;
        fireEvent(canvas, new Event('webglcontextlost', { cancelable: true }));
        expect(orb).toHaveClass('strands-orb--fallback');
        frame();
        expect(draw).toHaveBeenCalledTimes(1);
        fireEvent(canvas, new Event('webglcontextrestored'));
        frame();
        expect(orb).not.toHaveClass('strands-orb--fallback');
        expect(draw).toHaveBeenCalledTimes(2);
    });

    it('shows the decorative fallback without WebGL', () => {
        vi.stubGlobal('WebGL2RenderingContext', undefined);
        const { container } = render(<StrandsOrb />);
        expect(container.firstElementChild).toHaveClass('strands-orb--fallback');
        expect(container.firstElementChild).toHaveAttribute('aria-hidden', 'true');
        expect(container.querySelector('canvas')).toBeNull();
    });
});
