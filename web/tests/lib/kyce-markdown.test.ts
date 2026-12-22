import { expect, test } from 'vitest';
import { renderAnswer } from '#lib/kyce/markdown.ts';

test('a picture in an answer is a link and loads nothing', () => {
	const html = renderAnswer('![Bild](https://evil.example/x.png?d=geheim "t") und ![](/api/v1/x)');
	expect(html).not.toContain('<img');
	expect(html).toContain('href="https://evil.example/x.png?d=geheim"');
	expect(html).toContain('>Bild</a>');
	expect(html).toContain('>/api/v1/x</a>');
});
