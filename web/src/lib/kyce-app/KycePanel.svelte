<script lang="ts">
	// 1.95: the Kyce field of Mail, Calendar, Contacts and Notizen. It shows
	// what is selected, the tasks titand offers for it under the account's
	// rights (Zusammenfassen, Antwort vorschlagen, Termin daraus …) and a
	// field for an own question or a text to work on. The answer comes right
	// here, with Kyce's steps and the approval cards of a change; what the
	// answer hands back – a reply, an event – opens in the program, where
	// the person sends or saves it. The chat is also in Kyce ("In Kyce
	// öffnen"); one chat per selected thing while the field is open.
	import { onDestroy } from 'svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { apiErrorText, i18n, t, tOr } from '#lib/i18n/index.svelte.ts';
	import { itemLabel } from '#lib/kyce/logic.ts';
	import { renderAnswer } from '#lib/kyce/markdown.ts';
	import StepList from '#lib/kyce/StepList.svelte';
	import { answerStatusText } from '#lib/kyce/logic.ts';
	import { openInProgram } from '#lib/open-program.ts';
	import { areaLabel } from './kyce-app.ts';
	import {
		addressOf,
		askHelper,
		createPreset,
		eventDraft,
		eventHref,
		extractBlock,
		helperFits,
		itemsKey,
		keepReply,
		loadHelpers,
		replyHref,
		textHelpers,
		withoutBlock,
		type EventDraft,
		type Helper,
		type HelperFrom,
		type HelperState,
	} from './helpers.ts';
	import { HelperRun } from './helper-run.svelte.ts';
	import { openKyce, type KyceContext } from './open.ts';

	let {
		ctx,
		quote = '',
		phone = false,
		onclose,
		onclearquote,
		onchanged,
	}: {
		ctx: KyceContext;
		/** A passage the person marked (Notizen). */
		quote?: string;
		phone?: boolean;
		onclose: () => void;
		onclearquote?: () => void;
		/** A run ended: something may have changed (the note is read again). */
		onchanged?: () => void;
	} = $props();

	const from = $derived(
		(['mail', 'calendar', 'contacts', 'notes'] as const).includes(ctx.from as HelperFrom)
			? (ctx.from as HelperFrom)
			: null,
	);
	let helperState = $state<HelperState | null>(null);
	let loadError = $state('');
	let question = $state('');
	let copied = $state(false);
	let watchNote = $state(''),
		watchError = $state('');
	// What each question of this field was, in words (the prompt titand
	// builds is for Kyce): the n-th question of the chat.
	let asked = $state<string[]>([]);

	// Only a run that may have changed something reads the program again:
	// a task with the right to change, or an own question.
	let mayChange = false;
	const run = new HelperRun(() => {
		if (mayChange) onchanged?.();
	});
	onDestroy(() => run.destroy());

	// A quote handed over starts nothing by itself; a text of the context
	// (an older caller) stands in the field.
	let seededText = '';
	$effect(() => {
		const text = ctx.text ?? '';
		if (text === seededText) return;
		seededText = text;
		if (text) question = text;
	});

	$effect(() => {
		const f = from;
		if (!f) return;
		let gone = false;
		loadHelpers(f)
			.then((s) => {
				if (!gone) helperState = s;
			})
			.catch((e) => {
				if (!gone) loadError = apiErrorText(e);
			});
		return () => {
			gone = true;
		};
	});

	// Another thing selected: a new chat for it.
	let lastKey = '';
	$effect(() => {
		const key = itemsKey(ctx.items);
		if (key === lastKey) return;
		const first = !lastKey;
		lastKey = key;
		if (!first) {
			run.reset();
			asked = [];
			watchNote = watchError = '';
		}
	});

	const blocked = $derived(
		helperState?.blocked === 'off'
			? t('kyce.blocked.off')
			: helperState?.blocked === 'admin'
				? t('kyce.blocked.admin')
				: helperState?.blocked === 'stopped'
					? t('kyce.blocked.stopped')
					: helperState?.blocked === 'model'
						? t('kyce.blocked.noModel')
						: '',
	);
	const helpers = $derived(helperState?.helpers ?? []);
	const tasks = $derived(helpers.filter((h) => helperFits(h, ctx.items)));
	const fromText = $derived(textHelpers(helpers));
	const ask = $derived(askHelper(helpers));
	const answerOnly = $derived([
		...new Set(
			tasks
				.concat(fromText)
				.filter((h) => h.mode === 'answer')
				.map((h) => h.write ?? ''),
		),
	]);
	const asks = $derived(tasks.concat(fromText).some((h) => h.asks));
	const busy = $derived(run.starting || run.running);
	const canRun = $derived(!!helperState && !blocked && helperState.read);
	const mailItem = $derived(ctx.items.find((i) => i.kind === 'mail'));

	const label = (h: Helper) => tOr('kyceapp.helper.' + h.id, h.id);

	async function start(h: Helper, text = '') {
		if (!canRun || busy) return;
		const words = text && h.text !== 'data' ? `${label(h)}: ${text}` : label(h);
		mayChange = h.mode === 'do' || h.text === 'question';
		const ok = await run.start(h.id, {
			items: ctx.items,
			...(text ? { text } : {}),
			...(quote ? { quote } : {}),
			lang: i18n.locale,
		});
		if (ok) {
			asked = [...asked, words];
			if (text) question = '';
		}
	}
	async function sendQuestion() {
		const text = question.trim();
		if (!text || !canRun || busy) return;
		if (run.chatId) {
			// A follow-up in the field's chat; a quote goes along again.
			const full = quote
				? `${text}\n\n${t('kyceapp.helper.quoteFrame')} ${JSON.stringify(quote)}`
				: text;
			mayChange = true;
			if (await run.ask(full)) {
				asked = [...asked, text];
				question = '';
			}
		} else if (ask) await start(ask, text);
	}
	function keydown(e: KeyboardEvent) {
		if (e.key !== 'Enter' || e.shiftKey || e.isComposing) return;
		e.preventDefault();
		void sendQuestion();
	}

	// ---- the last answer and what it hands back ----
	const answers = $derived(run.turns.filter((x) => x.kind === 'answer'));
	const last = $derived(answers.at(-1));
	const lastDone = $derived(
		last && last.kind === 'answer' && !last.running && last.message.status !== 'failed'
			? last.content
			: '',
	);
	const replyText = $derived(extractBlock(lastDone, 'antwort'));
	const event = $derived(eventDraft(lastDone));
	function eventWhen(ev: EventDraft): string {
		const day = new Date(ev.date + 'T12:00:00');
		const date = Number.isNaN(day.getTime())
			? ev.date
			: day.toLocaleDateString(i18n.locale, {
					weekday: 'long',
					day: 'numeric',
					month: 'long',
					year: 'numeric',
				});
		const until = ev.endDate && ev.endDate !== ev.date ? ' – ' + ev.endDate : '';
		if (!ev.time) return t('kyceapp.helper.eventAllDay', { date }) + until;
		return `${date}, ${ev.time}${ev.end ? '–' + ev.end : ''}${until}`;
	}
	const back = () => (typeof location !== 'undefined' ? location.pathname + location.search : '');

	function openReply() {
		const r = mailItem?.ref;
		if (!r?.account || !r.folder || !r.uid || !replyText) return;
		const ref = { account: r.account, folder: r.folder, uid: r.uid };
		keepReply(ref, replyText);
		openInProgram(replyHref(ref, back().startsWith('/mail') ? back() : ''));
	}
	function openEvent() {
		if (!event) return;
		openInProgram(eventHref(event, back().startsWith('/calendar') ? back() : ''));
	}
	async function copy() {
		const text = replyText || withoutBlock(lastDone, 'termin');
		if (!text) return;
		try {
			await navigator.clipboard.writeText(text);
			copied = true;
			setTimeout(() => (copied = false), 2000);
		} catch {
			copied = false;
		}
	}
	function openInKyce() {
		if (run.chatId) openInProgram('/kyce?chat=' + encodeURIComponent(run.chatId));
		else void openKyce({ ...ctx, ...(question.trim() ? { text: question.trim() } : {}) });
	}

	// ---- watching (preset schedules) ----
	async function watch(kind: 'sender' | 'reply') {
		watchNote = watchError = '';
		const r = mailItem?.ref ?? {};
		try {
			const made =
				kind === 'sender'
					? await createPreset('watch-sender', { params: { sender: addressOf(r.from) } })
					: await createPreset('watch-reply', {
							params: {
								subject: mailItem?.label ?? '',
								...(r.from ? { sender: addressOf(r.from) } : {}),
								...(r.messageId ? { messageId: r.messageId } : {}),
							},
						});
			watchNote = t('kyceapp.helper.watchMade', { title: made.title });
		} catch (e) {
			watchError = apiErrorText(e);
		}
	}
	const canWatchSender = $derived(!!mailItem && !!addressOf(mailItem.ref?.from));
</script>

<section class="kyce-panel" class:phone aria-label={t('kyceapp.panel.title')} data-kyce-field>
	<header>
		<strong><Icon name="sparkle" size={18} />{t('kyceapp.panel.title')}</strong>
		<button type="button" class="icon" aria-label={t('common.close')} onclick={onclose}
			><Icon name="close" size={18} /></button
		>
	</header>
	<div class="body">
		{#if ctx.items.length}
			<p class="muted">{t('kyceapp.panel.about')}</p>
			<ul class="items">
				{#each ctx.items as item (item.kind + item.id)}
					<li class="chip">{itemLabel(item)}</li>
				{/each}
			</ul>
		{:else}
			<p class="muted">{t('kyceapp.helper.nothing')}</p>
		{/if}
		{#if quote}
			<div class="quote">
				<p class="label">{t('kyceapp.helper.quote')}</p>
				<blockquote>{quote}</blockquote>
				{#if onclearquote}<button type="button" class="btn btn-sm" onclick={onclearquote}
						><Icon name="close" size={14} />{t('kyceapp.helper.removeQuote')}</button
					>{/if}
			</div>
		{/if}

		{#if loadError}
			<p class="notice-error" role="alert">{loadError}</p>
		{:else if blocked}
			<p class="notice-warn" role="note" data-kyce-blocked>{blocked}</p>
		{:else if helperState && !helperState.read && from}
			<p class="notice-warn" role="note" data-kyce-noread>
				{t('kyceapp.helper.noRead', { area: areaLabel(from) })}
			</p>
		{:else if !helperState}
			<p class="muted" role="status">{t('common.loading')}</p>
		{/if}

		{#if canRun}
			{#if tasks.length}
				<div class="group" role="group" aria-label={t('kyceapp.helper.tasks')}>
					{#each tasks as h (h.id)}
						<button
							type="button"
							class="btn task"
							disabled={busy}
							data-helper={h.id}
							onclick={() => start(h, h.text === 'hint' ? question.trim() : '')}
							>{label(h)}{#if h.mode === 'answer'}<span class="tag"
									>{t('kyceapp.helper.showOnly')}</span
								>{/if}</button
						>
					{/each}
				</div>
			{/if}
			{#if answerOnly.length}
				<p class="muted small" data-kyce-answeronly>
					{t('kyceapp.helper.answerOnly', { area: answerOnly.map(areaLabel).join(', ') })}
				</p>
			{/if}
			{#if asks}<p class="muted small">{t('kyceapp.helper.asks')}</p>{/if}

			<label class="sr-only" for="kyce-panel-question">{t('kyce.composer.label')}</label>
			<textarea
				id="kyce-panel-question"
				class="field"
				rows="3"
				placeholder={tOr(
					'kyceapp.helper.placeholder.' + (from ?? 'mail'),
					t('kyceapp.panel.placeholder'),
				)}
				bind:value={question}
				onkeydown={keydown}></textarea>
			<div class="actions">
				{#if busy && run.running}
					<button type="button" class="btn" onclick={() => run.stop()}
						><Icon name="stop" size={16} />{t('kyce.composer.stop')}</button
					>
				{:else}
					<button
						type="button"
						class="btn btn-primary"
						disabled={!question.trim() || busy || (!ask && !run.chatId)}
						onclick={sendQuestion}><Icon name="send" size={16} />{t('kyceapp.panel.ask')}</button
					>
				{/if}
				{#each fromText as h (h.id)}
					<button
						type="button"
						class="btn"
						disabled={!question.trim() || busy}
						data-helper={h.id}
						onclick={() => start(h, question.trim())}
						>{label(h)}{#if h.mode === 'answer'}<span class="tag"
								>{t('kyceapp.helper.showOnly')}</span
							>{/if}</button
					>
				{/each}
			</div>
		{/if}

		{#if run.error}<p class="notice-error" role="alert">{run.error}</p>{/if}

		{#if run.chatId}
			<div class="answers" aria-live="polite" aria-busy={run.running}>
				{#each answers as turn, i (turn.message.id)}
					{#if turn.kind === 'answer'}
						{@const status = answerStatusText(turn.message.status)}
						<article class="a" aria-label={t('kyce.chat.answer')}>
							<p class="asked">
								<Icon name="sparkle" size={14} />{asked[i] ?? t('kyceapp.helper.task')}
							</p>
							<StepList steps={turn.steps} live={turn.running} />
							{#if turn.content}
								{@const ev = turn.running ? null : eventDraft(turn.content)}
								<div class="answer">
									{@html renderAnswer(ev ? withoutBlock(turn.content, 'termin') : turn.content)}
								</div>
								{#if ev}
									<dl class="event" data-kyce-event>
										<dt>{t('kyceapp.helper.eventTitle')}</dt>
										<dd>{ev.title}</dd>
										<dt>{t('kyceapp.helper.eventWhen')}</dt>
										<dd>{eventWhen(ev)}</dd>
										{#if ev.location}<dt>{t('kyceapp.helper.eventWhere')}</dt>
											<dd>{ev.location}</dd>{/if}
									</dl>
								{/if}
							{:else if turn.running}
								<p class="thinking" role="status">
									<span class="pulse" aria-hidden="true"></span>{t('kyce.chat.working')}
								</p>
							{/if}
							{#if status || turn.message.error}
								<p
									class={turn.message.status === 'stopped' ? 'notice-warn' : 'notice-error'}
									role="status"
								>
									{#if status}<strong>{status}</strong>{/if}
									{#if turn.message.error}<span>{turn.message.error}</span>{/if}
								</p>
							{/if}
						</article>
					{/if}
				{/each}
				{#if run.pending && !answers.length}
					<p class="thinking" role="status">
						<span class="pulse" aria-hidden="true"></span>{t('kyce.chat.working')}
					</p>
				{/if}
			</div>
			{#if lastDone}
				<div class="actions handoff">
					{#if replyText && mailItem}
						<button type="button" class="btn btn-primary" data-handoff="reply" onclick={openReply}
							><Icon name="reply" size={16} />{t('kyceapp.helper.openReply')}</button
						>
					{/if}
					{#if event}
						<button type="button" class="btn btn-primary" data-handoff="event" onclick={openEvent}
							><Icon name="calendar" size={16} />{t('kyceapp.helper.openEvent')}</button
						>
					{/if}
					<button type="button" class="btn" onclick={copy}
						><Icon name={copied ? 'check' : 'copy'} size={16} />{copied
							? t('kyceapp.helper.copied')
							: t('kyceapp.helper.copy')}</button
					>
				</div>
			{/if}
		{/if}

		{#if canRun && mailItem}
			<details class="watch">
				<summary><Icon name="eye" size={16} />{t('kyceapp.helper.watch')}</summary>
				<p class="muted small">{t('kyceapp.helper.watchText')}</p>
				<div class="actions">
					{#if canWatchSender}
						<button type="button" class="btn" data-watch="sender" onclick={() => watch('sender')}
							><Icon name="bell" size={16} />{t('kyceapp.helper.watchSender')}</button
						>
					{/if}
					<button type="button" class="btn" data-watch="reply" onclick={() => watch('reply')}
						><Icon name="clock" size={16} />{t('kyceapp.helper.watchReply')}</button
					>
				</div>
				{#if watchNote}<p class="notice-info" role="status">{watchNote}</p>
					<div class="actions">
						<button
							type="button"
							class="btn"
							data-to-schedules
							onclick={() => openInProgram('/kyce?schedules=1')}
							><Icon name="clock" size={16} />{t('kyceapp.preset.toSchedules')}</button
						>
					</div>{/if}
				{#if watchError}<p class="notice-error" role="alert">{watchError}</p>{/if}
			</details>
		{/if}

		<div class="actions foot">
			<button type="button" class="btn" onclick={openInKyce}
				><Icon name="external" size={16} />{t('kyceapp.panel.open')}</button
			>
		</div>
	</div>
</section>

<style>
	.kyce-panel {
		box-sizing: border-box;
		display: flex;
		flex-direction: column;
		height: 100%;
		min-height: 0;
		min-width: 0;
		background: var(--panel);
		color: var(--text);
	}
	.kyce-panel.phone {
		height: auto;
		max-height: 80dvh;
	}
	header {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		padding: 0.5rem 0.5rem 0.5rem 1rem;
	}
	header strong {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		margin-right: auto;
		font-size: 1.15rem;
	}
	.icon {
		width: 2.8rem;
		height: 2.8rem;
		display: grid;
		place-items: center;
		background: transparent;
		border: 0;
		color: inherit;
		border-radius: 0.7rem;
	}
	.body {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		overflow-x: hidden;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: 0 1rem 1rem;
	}
	.body p {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.small {
		font-size: 0.85rem;
	}
	.items {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.items .chip {
		max-width: 100%;
		box-sizing: border-box;
		white-space: normal;
		overflow-wrap: anywhere;
		min-width: 0;
		height: auto;
		display: inline-block;
	}
	.group,
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.btn {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
		max-width: 100%;
		white-space: normal;
		text-align: start;
		overflow-wrap: anywhere;
	}
	.tag {
		font-size: 0.75rem;
		padding: 0 0.35rem;
		border-radius: 0.4rem;
		border: 1px solid var(--border);
		color: var(--muted);
	}
	textarea {
		width: 100%;
		box-sizing: border-box;
		height: auto;
		min-height: 5.5rem;
		resize: vertical;
		overflow-wrap: anywhere;
	}
	.quote .label {
		font-size: 0.85rem;
		color: var(--muted);
	}
	.quote blockquote {
		margin: 0.25rem 0;
		padding: 0.4rem 0.6rem;
		border-inline-start: 3px solid var(--accent);
		background: var(--surface-2, var(--panel));
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		max-height: 10rem;
		overflow-y: auto;
	}
	.answers {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		border-top: 1px solid var(--border);
		padding-top: var(--space-2);
	}
	.a {
		display: flex;
		flex-direction: column;
		gap: var(--space-1-5);
		min-width: 0;
	}
	.asked {
		display: flex;
		align-items: center;
		gap: 0.35rem;
		font-weight: 600;
		font-size: 0.9rem;
	}
	.answer {
		min-width: 0;
		overflow-wrap: anywhere;
		line-height: 1.5;
	}
	.answer :global(:is(p, ul, ol, pre, table, blockquote, h1, h2, h3, h4)) {
		margin: 0 0 0.6rem;
	}
	.answer :global(> :last-child) {
		margin-bottom: 0;
	}
	.answer :global(a) {
		color: var(--accent);
		overflow-wrap: anywhere;
	}
	.answer :global(pre) {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		padding: 0.5rem 0.65rem;
		border-radius: 0.5rem;
		background: var(--surface-2, var(--bg));
		border: 1px solid var(--border);
	}
	.answer :global(code) {
		font-family: var(--font-mono, monospace);
		font-size: 0.9em;
	}
	.answer :global(table) {
		display: block;
		max-width: 100%;
		overflow-x: auto;
		border-collapse: collapse;
	}
	.answer :global(:is(th, td)) {
		border: 1px solid var(--border);
		padding: 0.25rem 0.45rem;
		overflow-wrap: anywhere;
	}
	.event {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr);
		gap: 0.25rem 0.75rem;
		margin: 0;
		padding: 0.6rem 0.75rem;
		border: 1px solid var(--border);
		border-radius: 0.6rem;
		background: var(--surface-2, var(--bg));
	}
	.event dt {
		color: var(--muted);
	}
	.event dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.thinking {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		color: var(--muted);
	}
	.pulse {
		width: 0.6rem;
		height: 0.6rem;
		border-radius: 50%;
		background: var(--accent);
		animation: pulse 1.2s ease-in-out infinite;
	}
	@keyframes pulse {
		50% {
			opacity: 0.3;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.pulse {
			animation: none;
		}
	}
	.watch summary {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		cursor: pointer;
		min-height: 2.75rem;
	}
	.watch {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.watch > * + * {
		margin-top: var(--space-2);
	}
	.foot {
		margin-top: auto;
		padding-top: var(--space-2);
	}
</style>
