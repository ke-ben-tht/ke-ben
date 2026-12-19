import { memo, useEffect, useLayoutEffect, useRef, type HTMLAttributes } from 'react';
import {
    createAsciiBackdropEngine,
    resolveBackdropSettings,
    serializeSettingsSignature,
    type AsciiBackdropEngineHandle,
    type AsciiBackdropOptions,
    type ResolvedBackdropSettings,
} from './asciiBackdrop/webglEngine';
import './AsciiBackdrop.css';

export interface AsciiBackdropProps
    extends Omit<HTMLAttributes<HTMLDivElement>, 'style'>,
        AsciiBackdropOptions {
    className?: string;
}

export const AsciiBackdrop = memo(function AsciiBackdrop({
    colors,
    characters,
    cellSize,
    density,
    glyphOpacity,
    gradientOpacity,
    glow,
    glyphBlur,
    speed,
    mouseInteraction,
    scrambleRadius,
    clickWave,
    lightMode,
    dpr,
    maxFps,
    idleTimeoutMs,
    paused,
    className = '',
    ...rest
}: AsciiBackdropProps) {
    const resolvedSettings = resolveBackdropSettings({
        colors,
        characters,
        cellSize,
        density,
        glyphOpacity,
        gradientOpacity,
        glow,
        glyphBlur,
        speed,
        mouseInteraction,
        scrambleRadius,
        clickWave,
        lightMode,
        dpr,
        maxFps,
        idleTimeoutMs,
        paused,
    });

    const settingsSignature = serializeSettingsSignature(resolvedSettings);
    const containerRef = useRef<HTMLDivElement | null>(null);
    const canvasRef = useRef<HTMLCanvasElement | null>(null);
    const engineRef = useRef<AsciiBackdropEngineHandle | null>(null);
    const lastSyncedSignatureRef = useRef<string>(settingsSignature);
    const mountGenerationRef = useRef(0);
    const settingsRef = useRef<ResolvedBackdropSettings>(resolvedSettings);
    settingsRef.current = resolvedSettings;

    useEffect(() => {
        const container = containerRef.current;
        const canvas = canvasRef.current;
        if (!container || !canvas) {
            return undefined;
        }
        const mountGeneration = mountGenerationRef.current + 1;
        mountGenerationRef.current = mountGeneration;
        const engine = createAsciiBackdropEngine(
            container,
            canvas,
            settingsRef.current,
            () => mountGenerationRef.current === mountGeneration,
        );
        engineRef.current = engine;
        return () => {
            engineRef.current = null;
            engine.dispose();
        };
    }, []);

    useLayoutEffect(() => {
        if (lastSyncedSignatureRef.current === settingsSignature) {
            return;
        }
        lastSyncedSignatureRef.current = settingsSignature;
        engineRef.current?.syncSettings(settingsRef.current);
    }, [settingsSignature]);

    return (
        <div
            ref={containerRef}
            className={`ascii-backdrop-container${className ? ` ${className}` : ''}`}
            {...rest}
        >
            <canvas ref={canvasRef} className="ascii-backdrop-canvas" aria-hidden="true" />
        </div>
    );
});
