import './ShieldPose.css';

type Pose = 'hug' | 'rest' | 'wave' | 'privacy' | 'umbrella' | 'listen';

export function ShieldPose({ pose, size = 84 }: { pose: Pose; size?: number }) {
    return (
        <span
            aria-hidden="true"
            className={`shield-pose shield-pose--${pose}`}
            style={{ width: size, height: size }}
        >
            {pose === 'hug' ? <span className="shield-pose-hands" /> : null}
        </span>
    );
}
