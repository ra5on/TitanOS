export type CalcMode = 'free' | 'salary' | 'expenses' | 'budget';
export type Calc = {
	kind: 'calc';
	mode: CalcMode;
	expression: string;
	fields: Record<Exclude<CalcMode, 'free'>, number[]>;
};
export const symbols = [
	'wallSwitch',
	'socket',
	'lamp',
	'fuse',
	'panel',
	'wall',
	'door',
	'window',
	'cabinet',
	'table',
	'shelf',
	'device',
	'disk',
	'netSwitch',
	'router',
	'ap',
	'rack',
	'monitor',
	'tailnet',
	'folder',
	'bench',
	'machine',
	'pipe',
	'valve',
	'pump',
	'person',
	'rectangle',
	'arrow',
	'decision',
] as const;
export type Shape = {
	id: string;
	symbol: (typeof symbols)[number];
	label: string;
	x: number;
	y: number;
	rotation?: number;
	scale?: number;
};
export type Drawing = { kind: 'draw'; nodes: Shape[]; edges: [string, string][] };
export type Slides = { kind: 'slides'; slides: { title: string; body: string }[] };
export type PdfRegion = { x: number; y: number; w: number; h: number };
export type PdfReference = {
	kind: 'pdf';
	attachment: string;
	page: number;
	caption: string;
	region: PdfRegion | null;
};
export type NoteBlock = (Calc | Drawing | Slides | PdfReference) & { key?: string };
export type BlockRange = { from: number; to: number; block: NoteBlock };
export const blockIcons = {
	calc: 'gridSmall',
	draw: 'tailnet',
	slides: 'monitor',
	pdf: 'fileText',
} as const;
export const blockTypes = ['calc', 'draw', 'slides', 'pdf'] as const;

export function newBlock(kind: NoteBlock['kind']): NoteBlock {
	const key = Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) =>
		b.toString(16).padStart(2, '0'),
	).join('');
	if (kind === 'pdf') return { key, kind, attachment: '', page: 1, caption: '', region: null };
	if (kind === 'calc')
		return {
			key,
			kind,
			mode: 'free',
			expression: '',
			fields: { salary: [0, 0, 52], expenses: [0, 0, 0], budget: [0, 0, 0] },
		};
	if (kind === 'draw') return { key, kind, nodes: [], edges: [] };
	return { key, kind, slides: [{ title: '', body: '' }] };
}

function record(value: unknown): value is Record<string, unknown> {
	return value !== null && typeof value === 'object' && !Array.isArray(value);
}
const isText = (value: unknown, length: number): value is string =>
	typeof value === 'string' && value.length <= length;
const coordinate = (n: unknown): n is number =>
	typeof n === 'number' && Number.isFinite(n) && n >= 0 && n <= 100;
function shape(value: unknown): value is Shape {
	return (
		record(value) &&
		typeof value.id === 'string' &&
		/^[a-zA-Z0-9_-]{1,64}$/.test(value.id) &&
		symbols.some((s) => s === value.symbol) &&
		isText(value.label, 160) &&
		coordinate(value.x) &&
		coordinate(value.y) &&
		(value.rotation === undefined ||
			(typeof value.rotation === 'number' && Number.isFinite(value.rotation))) &&
		(value.scale === undefined ||
			(typeof value.scale === 'number' && value.scale >= 0.5 && value.scale <= 2))
	);
}

/** Invalid or newer blocks are left as ordinary Markdown, preserving their source. */
export function parseBlock(source: string): NoteBlock | null {
	if (source.length > 1 << 20) return null;
	try {
		const v: unknown = JSON.parse(source);
		if (
			!record(v) ||
			(v.key !== undefined && (typeof v.key !== 'string' || !/^[a-z0-9_-]{1,64}$/i.test(v.key)))
		)
			return null;
		switch (v.kind) {
			case 'calc': {
				const fields = v.fields;
				if (
					!['free', 'salary', 'expenses', 'budget'].includes(String(v.mode)) ||
					!isText(v.expression, 256) ||
					!record(fields)
				)
					return null;
				for (const name of ['salary', 'expenses', 'budget']) {
					const row = fields[name];
					if (
						!Array.isArray(row) ||
						row.length !== 3 ||
						!row.every((n) => typeof n === 'number' && Number.isFinite(n) && n >= 0)
					)
						return null;
				}
				return v as Calc;
			}
			case 'draw': {
				if (
					!Array.isArray(v.nodes) ||
					v.nodes.length > 100 ||
					!v.nodes.every(shape) ||
					!Array.isArray(v.edges) ||
					v.edges.length > 200
				)
					return null;
				const ids = new Set(v.nodes.map((n) => n.id));
				if (
					ids.size !== v.nodes.length ||
					!v.edges.every(
						(e) =>
							Array.isArray(e) && e.length === 2 && e[0] !== e[1] && e.every((id) => ids.has(id)),
					)
				)
					return null;
				return v as Drawing;
			}
			case 'pdf': {
				const a = v.region;
				if (
					typeof v.attachment !== 'string' ||
					(v.attachment !== '' && !/^[a-f0-9]{16}$/.test(v.attachment)) ||
					typeof v.page !== 'number' ||
					!Number.isInteger(v.page) ||
					v.page < 1 ||
					v.page > 100000 ||
					!isText(v.caption, 400)
				)
					return null;
				if (
					a !== null &&
					(!record(a) ||
						![a.x, a.y, a.w, a.h].every(
							(n) => typeof n === 'number' && Number.isFinite(n) && n >= 0 && n <= 1,
						) ||
						Number(a.x) + Number(a.w) > 1.000001 ||
						Number(a.y) + Number(a.h) > 1.000001)
				)
					return null;
				return v as PdfReference;
			}
			case 'slides':
				return Array.isArray(v.slides) &&
					v.slides.length > 0 &&
					v.slides.length <= 100 &&
					v.slides.every((s) => record(s) && isText(s.title, 200) && isText(s.body, 5000))
					? (v as Slides)
					: null;
			default:
				return null;
		}
	} catch {
		return null;
	}
}

export function asFence(block: NoteBlock): string {
	return ['```titanos-note', JSON.stringify(block), '```'].join('\n');
}
export function replaceBlock(text: string, range: BlockRange, next: NoteBlock): string {
	const lines = text.split('\n');
	lines.splice(range.from, range.to - range.from, asFence(next));
	return lines.join('\n');
}

/** Finite decimal arithmetic, unary signs, brackets and postfix percentages. */
export function calculate(source: string): number | null {
	if (source.length > 256 || !source.trim()) return null;
	const tokens =
		source
			.replaceAll('×', '*')
			.replaceAll('÷', '/')
			.replaceAll('−', '-')
			.match(/(?:\d+(?:[,.]\d*)?|[,.]\d+)|[^\s]/gu) ?? [];
	let index = 0;
	function atom(): number {
		let sign = 1;
		while (tokens[index] === '+' || tokens[index] === '-')
			if (tokens[index++] === '-') sign = -sign;
		const item = tokens[index++];
		let n: number;
		if (item === '(') {
			n = sum();
			if (tokens[index++] !== ')') return NaN;
		} else
			n = item && /^(?:\d+(?:[,.]\d*)?|[,.]\d+)$/.test(item) ? Number(item.replace(',', '.')) : NaN;
		if (tokens[index] === '%') {
			n /= 100;
			index++;
		}
		return sign * n;
	}
	function product(): number {
		let value = atom();
		while (tokens[index] === '*' || tokens[index] === '/') {
			const op = tokens[index++],
				rhs = atom();
			value = op === '*' ? value * rhs : value / rhs;
		}
		return value;
	}
	function sum(): number {
		let value = product();
		while (tokens[index] === '+' || tokens[index] === '-') {
			const op = tokens[index++],
				rhs = product();
			value = op === '+' ? value + rhs : value - rhs;
		}
		return value;
	}
	const value = sum();
	return index === tokens.length && Number.isFinite(value) ? value : null;
}

export function result(calc: Calc): number | null {
	if (calc.mode === 'free') return calculate(calc.expression);
	const [a, b, c] = calc.fields[calc.mode];
	const value =
		calc.mode === 'salary'
			? (a * b * c) / 12
			: calc.mode === 'expenses'
				? a + b + c
				: a * b * (1 + c / 100);
	return Number.isFinite(value) ? value : null;
}
