<script lang="ts">
	// 1.63 (PLAN §147, owner: "einen Button habe, in den Notizen direkt mit
	// dem Agent arbeiten zu können"): the personal Agent beside the open
	// note. Quick actions (zusammenfassen, Checkliste daraus, weiterschreiben,
	// korrigieren, übersetzen) or an own question; the Agent reads the note
	// with notes_read and changes it only with notes_update – as everywhere
	// with its card: "Freigeben" or "Ablehnen" here. One chat per note
	// while the panel is open; the answers are also in the Agent's chats.
	// Never for a locked note (the Agent cannot read it).
	import { onDestroy } from 'svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { agentState, changeJob, createJob, getJob, type Job } from '../personal-agent/api.ts';
	import { answerHtml } from '../personal-agent/markdown.ts';

	let {
		note,
		onchanged,
		quote,
		onclearquote,
		onclose,
	}: {
		note: { id: string; title: string };
		onchanged: () => void;
		quote: string;
		onclearquote: () => void;
		onclose: () => void;
	} = $props();

	const ACTIONS = ['summary', 'checklist', 'continue', 'correct', 'translate'] as const;
	type Turn = { you: string; job: Job | null; error: string; proposals: Job[] };
	let turns = $state<Turn[]>([]);
	let question = $state('');
	let chatId = '';
	let inputError = $state('');
	let busy = $state(false);
	let alive = true;
	onDestroy(() => (alive = false));

	const m = (key: string, v?: Record<string, string | number>) =>
		t(('notes.agent.' + key) as MessageKey, v);
	const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
	const settled = (j: Job) => ['done', 'failed', 'canceled', 'waiting'].includes(j.status);

	async function follow(id: string): Promise<Job> {
		for (let i = 0; i < 400 && alive; i++) {
			const j = await getJob(id);
			if (settled(j)) return j;
			await wait(i < 10 ? 800 : 1500);
		}
		return getJob(id);
	}

	async function ask(text: string, shown: string, selected = '') {
		if (busy || !text.trim()) return;
		const prompt = selected
			? m('selectionFrame', { title: note.title || m('untitled'), id: note.id }) +
				'\n' +
				JSON.stringify(selected) +
				'\n\n' +
				text
			: m('frame', { title: note.title || m('untitled'), id: note.id }) + '\n\n' + text;
		if (new TextEncoder().encode(prompt).length > 16384) {
			inputError = m('tooLong');
			return;
		}
		inputError = '';
		question = '';
		busy = true;
		const turn: Turn = { you: shown, job: null, error: '', proposals: [] };
		turns = [...turns, turn];
		const i = turns.length - 1;
		try {
			const job = await createJob({
				tool: 'chat.ask',
				requestId: crypto.randomUUID(),
				prompt,
				...(chatId ? { chatId } : {}),
			});
			chatId = job.request.chatId ?? chatId;
			const done = await follow(job.id);
			turns[i].job = done;
			if (done.status === 'failed') turns[i].error = done.error || m('failed');
			// The cards of the answer: its waiting child jobs.
			const state = (await agentState()) as unknown as { jobs?: Job[] };
			turns[i].proposals = (state.jobs ?? []).filter(
				(x) => x.parent === done.id && x.status === 'waiting',
			);
		} catch (err) {
			turns[i].error = apiErrorText(err);
		} finally {
			busy = false;
		}
	}

	async function decide(turn: number, p: Job, yes: boolean) {
		try {
			await changeJob(p.id, yes ? 'approve' : 'cancel', p.token);
			turns[turn].proposals = turns[turn].proposals.filter((x) => x.id !== p.id);
			if (yes) {
				await follow(p.id);
				onchanged();
			}
		} catch (err) {
			turns[turn].error = apiErrorText(err);
		}
	}
	function send(e: SubmitEvent) {
		e.preventDefault();
		const q = question.trim();
		void ask(q, q, quote);
	}
</script>

<section class="na" aria-label={m('title')} data-notes-agent>
	<header>
		<Icon name="sparkle" size={18} /><b>{m('title')}</b>
		<button
			type="button"
			class="ic"
			title={t('common.close')}
			aria-label={t('common.close')}
			onclick={onclose}><Icon name="close" size={17} /></button
		>
	</header>
	{#if quote}
		<div class="quote">
			<strong>{m('passage')}</strong>
			<button
				type="button"
				class="ic"
				onclick={onclearquote}
				aria-label={m('removePassage')}
				title={m('removePassage')}><Icon name="close" size={16} /></button
			>
			<blockquote data-agent-quote>{quote}</blockquote>
		</div>
	{:else}
		<p class="muted small">{m('hint', { title: note.title || m('untitled') })}</p>
		<div class="chips">
			{#each ACTIONS as a (a)}<button
					type="button"
					class="chip"
					disabled={busy}
					onclick={() => void ask(m('do.' + a), m('label.' + a))}
					data-agent-action={a}>{m('label.' + a)}</button
				>{/each}
		</div>
	{/if}
	<div class="turns" aria-live="polite">
		{#each turns as turn, i (i)}
			<p class="you">{turn.you}</p>
			{#if turn.error}<p class="notice-error" role="alert">{turn.error}</p>
			{:else if !turn.job}<p class="muted small" role="status">{m('working')}</p>
			{:else if turn.job.result?.text}
				<!-- eslint-disable-next-line svelte/no-at-html-tags -->
				<div class="answer">{@html answerHtml(turn.job.result.text)}</div>
			{/if}
			{#each turn.proposals as p (p.id)}
				<div class="card" data-agent-card>
					<b>{p.preview?.title ?? m('change')}</b>
					{#if p.preview?.text}<pre>{p.preview.text}</pre>{/if}
					<div class="row">
						<button type="button" class="btn small-btn" onclick={() => void decide(i, p, false)}
							>{m('reject')}</button
						>
						<button
							type="button"
							class="btn small-btn btn-primary"
							onclick={() => void decide(i, p, true)}
							data-agent-approve>{m('approve')}</button
						>
					</div>
				</div>
			{/each}
		{/each}
	</div>
	{#if inputError}<p role="alert" class="notice-error">{inputError}</p>{/if}
	<form class="ask" onsubmit={send}>
		<textarea
			class="nf"
			rows="2"
			bind:value={question}
			placeholder={m(quote ? 'passagePlaceholder' : 'placeholder')}
			aria-label={m(quote ? 'passagePlaceholder' : 'placeholder')}
			onkeydown={(e) => {
				if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
					e.preventDefault();
					(e.currentTarget.form as HTMLFormElement).requestSubmit();
				}
			}}
			data-agent-question></textarea>
		<button type="submit" class="btn btn-primary" disabled={busy || !question.trim()}
			>{m('send')}</button
		>
	</form>
</section>

<style>
	.na {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3);
		height: 100%;
		min-height: 0;
		color: var(--text);
	}
	header {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
	header b {
		flex: 1;
	}
	.ic {
		display: grid;
		place-items: center;
		width: 32px;
		height: 32px;
		border: 0;
		border-radius: 8px;
		background: none;
		color: var(--text);
		cursor: pointer;
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.chip {
		min-height: 32px;
		padding: 0 12px;
		border: 0;
		border-radius: 999px;
		background: var(--srow-bg);
		color: var(--text);
		font: inherit;
		font-size: var(--text-sm);
		cursor: pointer;
	}
	.chip:disabled {
		opacity: 0.5;
	}
	.turns {
		flex: 1 1 auto;
		min-height: 0;
		overflow-y: auto;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.you {
		align-self: flex-end;
		max-width: 90%;
		margin: 0;
		padding: 6px 12px;
		border-radius: 14px;
		background: color-mix(in srgb, var(--accent) 20%, transparent);
		overflow-wrap: break-word;
	}
	.answer {
		overflow-wrap: break-word;
		line-height: 1.5;
	}
	.answer :global(p) {
		margin: 0 0 0.5em;
	}
	.card {
		display: flex;
		flex-direction: column;
		gap: 6px;
		padding: var(--space-2) var(--space-3);
		border-radius: 12px;
		background: var(--srow-bg);
		border: 1px solid var(--srow-line);
	}
	.card pre {
		margin: 0;
		max-height: 12rem;
		overflow: auto;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		font-size: 0.85em;
	}
	.row {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
		justify-content: flex-end;
	}
	.ask {
		display: flex;
		gap: var(--space-2);
		align-items: flex-end;
	}
	.ask textarea {
		flex: 1;
		min-width: 0;
		resize: vertical;
		padding: var(--space-2);
		background: color-mix(in srgb, var(--text) 9%, transparent);
		border: 1px solid color-mix(in srgb, var(--text) 14%, transparent);
		border-radius: var(--radius-ctl, 10px);
		color: var(--text);
		font: inherit;
	}
	.quote {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: 2px 6px;
		background: var(--chip);
		border: 1px solid var(--border);
		border-radius: 15px;
		padding: 4px 12px 10px;
	}
	.quote strong {
		font-size: var(--text-sm);
	}
	.quote .ic {
		min-height: 44px;
		min-width: 44px;
	}
	.quote blockquote {
		grid-column: 1/-1;
		margin: 0;
		border-inline-start: 3px solid var(--accent);
		padding-inline-start: 10px;
		overflow: auto;
		max-height: 5.5em;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.muted {
		color: var(--text);
	}
</style>
