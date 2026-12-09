// 1.94: Kyce's chat – Enter sends and the focus stays in the field,
// Shift+Enter is a new line, and a chat with missing fields, a long URL and
// a wide table shows words, never "undefined".
import { expect, test, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { i18n } from '#lib/i18n/index.svelte.ts';
import ChatView from '#lib/kyce/ChatView.svelte';
import Composer from '#lib/kyce/Composer.svelte';
import type { Chat } from '#lib/kyce/types.ts';

i18n.locale = 'de';

test('Enter sends, the field is emptied and keeps the focus', async () => {
	const onsend = vi.fn(async () => true);
	render(Composer, { props: { onsend } });
	const field = screen.getByLabelText('Frage an Kyce') as HTMLTextAreaElement;
	field.focus();
	await fireEvent.input(field, { target: { value: 'Wie spät ist es?' } });
	await fireEvent.keyDown(field, { key: 'Enter' });
	await waitFor(() => expect(onsend).toHaveBeenCalledWith('Wie spät ist es?'));
	await waitFor(() => expect(field.value).toBe(''));
	expect(document.activeElement).toBe(field);
	expect(field.disabled).toBe(false);
});

test('Shift+Enter and an input method do not send', async () => {
	const onsend = vi.fn(async () => true);
	render(Composer, { props: { onsend } });
	const field = screen.getByLabelText('Frage an Kyce') as HTMLTextAreaElement;
	await fireEvent.input(field, { target: { value: 'Zeile eins' } });
	await fireEvent.keyDown(field, { key: 'Enter', shiftKey: true });
	await fireEvent.keyDown(field, { key: 'Enter', isComposing: true });
	expect(onsend).not.toHaveBeenCalled();
});

test('a failed send keeps the text', async () => {
	const onsend = vi.fn(async () => false);
	render(Composer, { props: { onsend } });
	const field = screen.getByLabelText('Frage an Kyce') as HTMLTextAreaElement;
	await fireEvent.input(field, { target: { value: 'Noch da?' } });
	await fireEvent.keyDown(field, { key: 'Enter' });
	await waitFor(() => expect(onsend).toHaveBeenCalled());
	expect(field.value).toBe('Noch da?');
});

test('a chat with missing fields shows no "undefined"', () => {
	const chat = {
		id: 'c1',
		messages: [
			{ id: 'm1', role: 'user' },
			{
				id: 'm2',
				role: 'assistant',
				content:
					'Siehe https://example.org/' +
					'sehr-lang/'.repeat(40) +
					'\n\n| a | b | c |\n|---|---|---|\n| ' +
					'x'.repeat(200) +
					' | y | z |\n\n<script>alert(1)</script> [klick](javascript:alert(1))',
				steps: [{ name: 'mail_search' }, {}],
			},
			{ id: 'm3', role: 'assistant', status: 'failed' },
		],
	} as unknown as Chat;
	const { container } = render(ChatView, {
		props: { chat, onsend: async () => true, onstop: () => {} },
	});
	const html = container.innerHTML;
	expect(html).not.toMatch(/undefined|NaN|Invalid Date/);
	expect(container.querySelector('script')).toBeNull();
	expect(container.querySelector('a[href^="javascript"]')).toBeNull();
	expect(container.textContent).toContain('Fehlgeschlagen');
});

test('without a chat the start shows examples that fill the field', async () => {
	render(ChatView, { props: { chat: null, onsend: async () => true, onstop: () => {} } });
	const example = screen.getByRole('button', { name: /ungelesenen Mails/ });
	await fireEvent.click(example);
	const field = screen.getByLabelText('Frage an Kyce') as HTMLTextAreaElement;
	await waitFor(() => expect(field.value).toContain('ungelesenen Mails'));
});
