import type { BlockRange } from './blocks.ts';
export type Structure = { kind: 'task' | 'table'; from: number; to: number; itemEnd?: number };
export type Piece = {
	kind: 'text' | 'tool' | 'task' | 'table';
	from: number;
	to: number;
	start: number;
	end: number;
	value: string;
	tool?: BlockRange;
	itemEnd?: number;
	prefix: string;
	suffix: string;
};

/** Ranges refer to the unmodified source. Empty gaps between objects become
 * insertion points, including a final object without a trailing newline. */
export function documentPieces(text: string, objects: Structure[], tools: BlockRange[]): Piece[] {
	const lines = text.split('\n'),
		offsets = [0];
	for (const line of lines) offsets.push(offsets[offsets.length - 1] + line.length + 1);
	const parts: Piece[] = [];
	const blocks = [
		...objects,
		...tools.map((tool) => ({ kind: 'tool' as const, from: tool.from, to: tool.to, tool })),
	].sort((a, b) => a.from - b.from);
	function add(kind: Piece['kind'], from: number, to: number, extra: Partial<Piece> = {}) {
		const start = Math.min(text.length, offsets[from] ?? text.length);
		let end = to > from ? Math.min(text.length, (offsets[to] ?? text.length + 1) - 1) : start;
		if (end > start && text[end - 1] === '\r') end--;
		parts.push({
			kind,
			from,
			to,
			start,
			end,
			value: text.slice(start, end),
			prefix: '',
			suffix: '',
			...extra,
		});
	}
	let line = 0;
	for (const item of blocks) {
		if (item.from < line) continue;
		if (item.from > line || item.kind === 'tool' || parts.at(-1)?.kind === 'tool')
			add('text', line, item.from, { suffix: item.from === line ? '\n' : '' });
		add(
			item.kind,
			item.from,
			item.to,
			'tool' in item ? { tool: item.tool } : { itemEnd: item.itemEnd },
		);
		line = item.to;
	}
	add('text', line, lines.length, { prefix: line >= lines.length ? '\n' : '' });
	return parts;
}
type Cell = { start: number; end: number; value: string };
export function cellsIn(line: string): Cell[] {
	const edges: number[] = [];
	for (let i = 0; i < line.length; i++) if (line[i] === '|' && line[i - 1] !== '\\') edges.push(i);
	const first = edges[0],
		last = edges.at(-1);
	let start = first !== undefined && !line.slice(0, first).trim() ? edges.shift()! + 1 : 0;
	let end = line.length;
	if (last !== undefined && last >= start && !line.slice(last + 1).trim()) {
		end = last;
		edges.pop();
	}
	return [...edges, end].map((edge) => {
		const raw = line.slice(start, edge);
		const lead = raw.trim() ? (raw.match(/^\s*/)?.[0].length ?? 0) : Math.min(raw.length, 1);
		const begin = start + lead,
			finish = Math.max(begin, edge - (raw.match(/\s*$/)?.[0].length ?? 0));
		start = edge + 1;
		return { start: begin, end: finish, value: line.slice(begin, finish).replace(/\\\|/g, '|') };
	});
}
export function editCell(source: string, row: number, col: number, value: string): string {
	const lines = source.split('\n'),
		line = lines[row],
		cells = cellsIn(line),
		cell = cells[col];
	const escaped = value.replaceAll('|', '\\|');
	if (cell) lines[row] = line.slice(0, cell.start) + escaped + line.slice(cell.end);
	else
		lines[row] =
			line.trimEnd().replace(/\|$/, '') + ' | '.repeat(col - cells.length + 1) + escaped + ' |';
	return lines.join('\n');
}
export type TableAction = 'rowAdd' | 'rowRemove' | 'colAdd' | 'colRemove';
export function changeTable(source: string, row: number, col: number, action: TableAction): string {
	const lines = source.split('\n'),
		width = cellsIn(lines[0]).length;
	if (action === 'rowAdd') lines.splice(Math.max(2, row + 1), 0, '|' + '   |'.repeat(width));
	if (action === 'rowRemove' && row >= 2) lines.splice(row, 1);
	if (action === 'colAdd' || (action === 'colRemove' && width > 1)) {
		for (let i = 0; i < lines.length; i++) {
			const cells = cellsIn(lines[i]);
			// Preserve every existing cell's original escapes and the alignment rule.
			const raw = cells.map((c) => lines[i].slice(c.start, c.end));
			if (action === 'colAdd') {
				while (raw.length < col + 1) raw.push('');
				raw.splice(col + 1, 0, i === 1 ? '---' : '');
			} else raw.splice(col, 1);
			lines[i] = '| ' + raw.join(' | ') + ' |';
		}
	}
	return lines.join('\n');
}
