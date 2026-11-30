// Markdown-it supplies the complete list item range, including nested content.
export type Task = { start: number; end: number };
export type TaskChange = 'edit' | 'add' | 'copy' | 'remove' | 'up' | 'down';

export function taskText(line: string): string {
	return line.replace(/^(\s*(?:>\s*)*(?:[-*+]|\d+[.)])\s+\[[ xX]\])\s*/, '');
}

export function changeTask(
	text: string,
	item: Task,
	kind: TaskChange,
	value = '',
	sibling?: Task,
): string {
	const lines = text.split('\n');
	const { start, end } = item;
	const match = /^(\s*(?:>\s*)*(?:[-*+]|\d+[.)])\s+)\[([ xX])\]/.exec(lines[start] ?? '');
	if (!match || start < 0 || end <= start || end > lines.length) return text;
	const content = lines.slice(start, end);
	while (content.length > 1 && !content.at(-1)?.trim()) content.pop();
	const after = start + content.length;
	switch (kind) {
		case 'edit':
			lines[start] = match[0] + ' ' + value;
			break;
		case 'add':
			lines.splice(after, 0, match[1] + '[ ] ' + value);
			break;
		case 'copy':
			lines.splice(after, 0, ...content);
			break;
		case 'remove':
			lines.splice(start, content.length);
			break;
		case 'up':
		case 'down': {
			if (!sibling) return text;
			const [first, second] = kind === 'up' ? [sibling, item] : [item, sibling];
			if (first.end !== second.start) return text;
			const a = lines.slice(first.start, first.end);
			const b = lines.slice(second.start, second.end);
			const gap: string[] = [];
			while (a.length && !a.at(-1)?.trim()) gap.unshift(a.pop()!);
			const tail: string[] = [];
			while (b.length && !b.at(-1)?.trim()) tail.unshift(b.pop()!);
			lines.splice(first.start, second.end - first.start, ...b, ...gap, ...a, ...tail);
			break;
		}
	}
	return lines.join('\n');
}
