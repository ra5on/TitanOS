import type { Figure } from './activity.ts';

// 1.50 (PLAN §136, approved draft "Agent-Bewegungen"): where each of the
// three dots is in each figure, at a moment t of its cycle (0 … 1). Places
// are in half widths of the figure; scale and opacity as in the draft.
// Only transform and opacity change – no filter, no blur (WebKit kept
// blurred frames, §135).

export type DotState = { x: number; y: number; s: number; o: number };

/** Length of one cycle in ms, as in the draft. */
export const periods: Record<Figure, number> = {
	wave: 1200,
	orbit: 1600,
	gather: 1800,
	write: 1500,
	spin: 2400,
	swap: 1400,
	signal: 1600,
	breathe: 2600,
};

const TAU = Math.PI * 2;
const frac = (v: number) => v - Math.floor(v);
const lerp = (a: number, b: number, k: number) => a + (b - a) * k;
/** 0 → 1 → 0 over one cycle, soft at both ends (ease-in-out). */
const swing = (u: number) => Math.sin(Math.PI * frac(u)) ** 2;
const easeOut = (u: number) => 1 - (1 - u) ** 2;
const easeInOut = (u: number) => 0.5 - Math.cos(Math.PI * u) / 2;

export function dotAt(figure: Figure, i: number, t: number): DotState {
	const row = (i - 1) * 0.56;
	switch (figure) {
		case 'wave':
			// Nachdenken: a soft wave from left to right (as before).
			return { x: row, y: -0.28 * swing(t - i * 0.125), s: 1, o: 1 };
		case 'orbit': {
			// Suchen: circling, as if looking around.
			const a = TAU * (t + i / 3);
			return { x: Math.cos(a) * 0.61, y: Math.sin(a) * 0.61, s: 1, o: 1 };
		}
		case 'gather': {
			// Zusammentragen: the three run together, merge and part again.
			const k = swing(t);
			const from = [
				[-0.72, 0.39],
				[0, -0.67],
				[0.72, 0.39],
			][i];
			return { x: from[0] * (1 - k), y: from[1] * (1 - k), s: 1 + 0.25 * k, o: 1 };
		}
		case 'write': {
			// Schreiben: a line written from left to right, again and again.
			const u = frac(t - i * 0.08);
			const k = easeInOut(Math.min(1, u / 0.7));
			const o = u < 0.15 ? u / 0.15 : u < 0.7 ? 1 : 1 - (u - 0.7) / 0.3;
			return { x: lerp(-0.78, 0.78, k), y: 0, s: 1, o };
		}
		case 'spin': {
			// Prüfen und messen: a turning triangle, its dots pulse in turn.
			const a = TAU * t + (i * TAU) / 3 - Math.PI / 2;
			return {
				x: Math.cos(a) * 0.56,
				y: Math.sin(a) * 0.56,
				s: 1 + 0.4 * swing(2 * t - i / 3),
				o: 1,
			};
		}
		case 'swap': {
			// Rechnen: two dots swap places like counters, the third hops.
			if (i === 2) {
				const y =
					t < 0.4
						? 0
						: t < 0.6
							? lerp(0, -0.33, easeInOut((t - 0.4) / 0.2))
							: lerp(-0.33, 0, easeInOut((t - 0.6) / 0.4));
				return { x: 0.61, y, s: 1, o: 1 };
			}
			const k = swing(t);
			return { x: i === 0 ? lerp(-0.61, 0, k) : lerp(0, -0.61, k), y: 0, s: 1, o: 1 };
		}
		case 'signal': {
			// Verbinden: the outer dots go out like a signal, the middle pulses.
			if (i === 1) return { x: 0, y: 0, s: 1.2 - 0.35 * swing(t), o: 1 };
			const k = easeOut(Math.min(1, t / 0.8));
			return { x: (i === 0 ? -0.78 : 0.78) * k, y: 0, s: 1, o: 1 - 0.8 * k };
		}
		case 'breathe': {
			// Wartet: calm breathing in a row, slower.
			const k = swing(t - i * 0.115);
			return { x: row, y: 0, s: 0.8 + 0.2 * k, o: 0.35 + 0.65 * k };
		}
	}
}

/** The still picture: the dots in a row, as with reduced motion. */
export function restAt(i: number): DotState {
	return { x: (i - 1) * 0.56, y: 0, s: 1, o: 1 };
}

/** A dot's state as CSS; places in % of the dot (the figure is 1 / 0.18 dots wide). */
export function css(d: DotState): { transform: string; opacity: string } {
	const unit = 100 / (2 * 0.18);
	const n = (v: number, digits: number) => (Math.abs(v) < 0.005 ? 0 : v).toFixed(digits);
	return {
		transform: `translate3d(${n(d.x * unit, 2)}%,${n(d.y * unit, 2)}%,0) scale(${n(d.s, 3)})`,
		opacity: d.o.toFixed(3),
	};
}

/** The key frames of one cycle of a dot. */
export function frames(figure: Figure, i: number, steps = 48): Keyframe[] {
	return Array.from({ length: steps + 1 }, (_, n) => css(dotAt(figure, i, n / steps)));
}
