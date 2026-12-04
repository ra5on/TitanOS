<script lang="ts">
	// 1.83 (AP E.3): Aufträge › Freigaben. What runs without the person queued
	// for approval, grouped by run, with a count. The card of a run (also the
	// push link /agent?approvals=<run>) shows each action in plain words – a
	// mail with recipients, subject and text – with Freigeben, Ablehnen (an
	// optional reason) and Ändern (the job's own card). "Alle freigeben" takes
	// only entries without a sensitive warning; sensitive ones one by one or
	// after a confirmation that lists every recipient and target. An entry
	// that waits for another one is shown as such, in words; an expired one
	// can start a new run of its task. Every approval is the existing job's
	// approval (its token), checked again by titand.
	import Icon from '#lib/components/Icon.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import {
		decideApproval,
		listApprovals,
		type Approval,
		type Capability,
		type Job,
	} from './api.ts';
	import { msg } from './labels.ts';
	import { mailToSend, proposalView } from './proposal.ts';
	import type { IconName } from '#lib/components/Icon.svelte';
	let {
		jobs = [],
		caps = [],
		open = $bindable(''),
		onselect,
		onchanged,
		pendingCount = $bindable(0),
	}: {
		/** The jobs of the account: a change of them reloads the approvals. */
		jobs?: Job[];
		caps?: Capability[];
		/** The run whose card is open ('' none). */
		open?: string;
		onselect?: (job: Job) => void;
		onchanged?: () => void | Promise<void>;
		/** 1.83 (AP M): the number of pending approvals, for the badge of the section. */
		pendingCount?: number;
	} = $props();
	let list = $state<Approval[]>([]),
		error = $state(''),
		busy = $state(false),
		rejecting = $state(''),
		reason = $state(''),
		confirmSensitive = $state(false),
		editing = $state(''),
		editTo = $state(''),
		editSubject = $state(''),
		editText = $state('');

	async function load() {
		try {
			const items = await listApprovals({ state: 'all' });
			list = Array.isArray(items) ? items : [];
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	$effect(() => {
		// Reload whenever the jobs of the account change (polled by the page).
		void jobs.map((j) => j.id + j.status + (j.token ?? '')).join();
		void load();
	});
	const pending = $derived(list.filter((a) => a.state === 'pending'));
	$effect(() => {
		pendingCount = pending.length;
	});
	const runs = $derived.by(() => {
		const out: { run: string; title: string; count: number }[] = [];
		for (const a of pending) {
			const known = out.find((r) => r.run === a.runId);
			if (known) known.count++;
			else out.push({ run: a.runId, title: a.taskTitle || a.title, count: 1 });
		}
		return out;
	});
	const entries = $derived(
		list
			.filter((a) => a.runId === open)
			.toSorted((x, y) =>
				x.created === y.created ? x.ref.localeCompare(y.ref) : x.created < y.created ? -1 : 1,
			),
	);
	const title = $derived(entries[0]?.taskTitle || msg('approvals.title'));
	const ready = (a: Approval) =>
		a.state === 'pending' &&
		a.job?.status === 'waiting' &&
		!!a.job.token &&
		!a.halted &&
		!a.waits?.length;
	const bundle = $derived(entries.filter((a) => ready(a) && !a.sensitive));
	const sensitive = $derived(entries.filter((a) => ready(a) && a.sensitive));

	function rows(a: Approval) {
		const view = a.job ? proposalView(a.job, caps, a.job.preview?.text ?? '') : null;
		return view?.rows ?? [];
	}
	function sentence(a: Approval) {
		const view = a.job ? proposalView(a.job, caps, a.job.preview?.text ?? '') : null;
		return view?.sentence || a.title;
	}
	function when(value?: string) {
		return value
			? new Date(value).toLocaleString(undefined, {
					day: 'numeric',
					month: 'numeric',
					hour: '2-digit',
					minute: '2-digit',
				})
			: '';
	}
	function stateOf(a: Approval): { icon: IconName; text: string } {
		switch (a.state) {
			case 'pending':
				if (a.halted) return { icon: 'pause', text: msg('approvals.halted') };
				if (a.waits?.length)
					return {
						icon: 'clock',
						text: t('pa.approvals.waits' as MessageKey, { refs: a.waits.join(', ') }),
					};
				if (a.job?.status !== 'waiting') return { icon: 'clock', text: msg('approvals.preparing') };
				return {
					icon: 'lock',
					text: t('pa.approvals.pendingUntil' as MessageKey, { time: when(a.expires) }),
				};
			case 'approved':
			case 'executing':
				return { icon: 'clock', text: msg('approvals.state.' + a.state) };
			case 'executed':
				return { icon: 'check', text: msg('approvals.state.executed') };
			case 'failed':
				return {
					icon: 'warning',
					text: msg(
						a.reason === 'uncertain' ? 'approvals.state.uncertain' : 'approvals.state.failed',
					),
				};
			case 'rejected':
				return {
					icon: 'close',
					text:
						a.reason && a.reason !== 'canceled'
							? t('pa.approvals.rejectedBecause' as MessageKey, { reason: a.reason })
							: msg(
									a.reason === 'canceled'
										? 'approvals.state.cancelled'
										: 'approvals.state.rejected',
								),
				};
			case 'expired':
				return { icon: 'warning', text: msg('approvals.state.expired') };
			default:
				return { icon: 'minus', text: msg('approvals.state.' + a.state) };
		}
	}
	async function run(work: () => Promise<unknown>) {
		if (busy) return;
		busy = true;
		error = '';
		try {
			await work();
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			await load();
			await onchanged?.();
			busy = false;
		}
	}
	const approve = (a: Approval) =>
		run(() => decideApproval(a.id, 'approve', { token: a.job?.token }));
	const approveAll = (items: Approval[]) =>
		run(async () => {
			for (const a of items) await decideApproval(a.id, 'approve', { token: a.job?.token });
			confirmSensitive = false;
		});
	const reject = (a: Approval) =>
		run(async () => {
			await decideApproval(a.id, 'reject', { reason: reason.trim() });
			rejecting = '';
			reason = '';
		});
	const requeue = (a: Approval) => run(() => decideApproval(a.id, 'requeue'));
	// 1.83 (AP F.5): a mail the Agent wants to send is edited here (recipients,
	// subject, text) and bound to the same waiting job with "revise"; titand
	// builds the card again and it waits for the approval once more.
	function strings(v: unknown): string[] {
		return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [];
	}
	function startEdit(a: Approval) {
		const mail = mailToSend(a.job);
		if (!mail) return;
		editing = a.id;
		editTo = strings(mail.args.to).join(', ');
		editSubject = typeof mail.args.subject === 'string' ? mail.args.subject : '';
		editText = typeof mail.args.text === 'string' ? mail.args.text : '';
	}
	const editRecipients = $derived(
		editTo
			.split(/[,;\n]/)
			.map((x) => x.trim())
			.filter(Boolean),
	);
	const saveEdit = (a: Approval) =>
		run(async () => {
			const mail = mailToSend(a.job);
			if (!mail || !a.job?.token) return;
			await decideApproval(a.id, 'revise', {
				token: a.job.token,
				args: {
					tool: 'mail_send',
					args: { ...mail.args, to: editRecipients, subject: editSubject, text: editText },
				},
			});
			editing = '';
		});
</script>

<section class="pa-approvals" aria-labelledby="pa-approvals-title">
	<div class="pa-title-row">
		<h2 id="pa-approvals-title">
			{msg('approvals.title')}{#if pending.length}<span
					class="pa-approvals-count"
					aria-label={t('pa.approvals.count' as MessageKey, { n: pending.length })}
					>{pending.length}</span
				>{/if}
		</h2>
	</div>
	{#if error && !open}<p class="pa-warning" role="alert">{error}</p>{/if}
	{#if !runs.length}<p class="pa-muted">{msg('approvals.none')}</p>{/if}
	<div class="pa-row-list">
		{#each runs as r (r.run)}<button class="pa-row" onclick={() => (open = r.run)}
				><i><Icon name="lock" /></i><span
					><b>{r.title}</b><small>{t('pa.approvals.waitingN' as MessageKey, { n: r.count })}</small
					></span
				><Icon name="chevronRight" /></button
			>{/each}
	</div>
</section>

{#if open}
	<Dialog
		{title}
		wide
		locked={busy}
		onclose={() => {
			open = '';
			rejecting = '';
			confirmSensitive = false;
		}}
	>
		<div class="pa-approval-card">
			{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
			{#if !entries.length}<p class="pa-muted">{msg('approvals.noneRun')}</p>{/if}
			{#if bundle.length > 1 || (bundle.length && sensitive.length)}<button
					class="pa-primary"
					disabled={busy}
					onclick={() => approveAll(bundle)}
					><Icon name="check" />{t('pa.approvals.approveAll' as MessageKey, {
						n: bundle.length,
					})}</button
				>{/if}
			{#if sensitive.length > 1}
				{#if confirmSensitive}
					<div
						class="pa-warning pa-approval-confirm"
						role="group"
						aria-labelledby="pa-approval-confirm"
					>
						<p id="pa-approval-confirm">
							<Icon name="shield" />{t('pa.approvals.confirmSensitive' as MessageKey, {
								n: sensitive.length,
							})}
						</p>
						<ul>
							{#each sensitive as a (a.id)}<li>
									<b>{a.ref} · {sentence(a)}</b>
									{#each rows(a) as row}<span class="pa-approval-row">{row.label}: {row.value}</span
										>{:else}<span class="pa-approval-row">{a.summary}</span>{/each}
								</li>{/each}
						</ul>
						<div class="pa-approval-actions">
							<button class="pa-button" disabled={busy} onclick={() => (confirmSensitive = false)}
								>{msg('back')}</button
							><button class="pa-primary" disabled={busy} onclick={() => approveAll(sensitive)}
								>{t('pa.approvals.confirmAll' as MessageKey, { n: sensitive.length })}</button
							>
						</div>
					</div>
				{:else}<button class="pa-button" disabled={busy} onclick={() => (confirmSensitive = true)}
						><Icon name="shield" />{t('pa.approvals.sensitiveAll' as MessageKey, {
							n: sensitive.length,
						})}</button
					>{/if}
			{/if}
			<ol class="pa-approval-list">
				{#each entries as a (a.id)}
					{@const s = stateOf(a)}
					<li class="pa-approval-item" class:waits={a.state === 'pending' && !!a.waits?.length}>
						<div class="pa-approval-head">
							<b>{a.ref} · {sentence(a)}</b>
							{#if a.sensitive}<small class="pa-approval-tag"
									><Icon name="shield" size={12} />{msg('approvals.sensitive')}</small
								>{/if}
						</div>
						<p class="pa-status"><Icon name={s.icon} size={14} />{s.text}</p>
						{#if rows(a).length}<dl class="pa-fields">
								{#each rows(a) as row}<div>
										<dt>{row.label}</dt>
										<dd>{row.value}</dd>
									</div>{/each}
							</dl>
						{:else if a.summary}<p class="pa-readable">{a.summary}</p>{/if}
						{#each mailToSend(a.job)?.warn ?? [] as to (to)}<p class="pa-warning" role="note">
								<Icon name="warning" />{t('pa.approvals.recipientWarn' as MessageKey, { to })}
							</p>{/each}
						{#if a.state === 'executed' && a.result}<p class="pa-readable">{a.result}</p>{/if}
						{#if ready(a)}
							{#if editing === a.id}
								<form
									class="pa-approval-edit"
									onsubmit={(e) => {
										e.preventDefault();
										void saveEdit(a);
									}}
								>
									<label
										>{msg('approvals.edit.to')}<input
											class="field"
											required
											bind:value={editTo}
											autocomplete="off"
										/></label
									>
									<label
										>{msg('approvals.edit.subject')}<input
											class="field"
											maxlength="1000"
											bind:value={editSubject}
										/></label
									>
									<label
										>{msg('approvals.edit.text')}<textarea
											class="field"
											rows="8"
											bind:value={editText}></textarea></label
									>
									<small>{msg('approvals.edit.hint')}</small>
									<div class="pa-approval-actions">
										<button
											type="button"
											class="pa-button"
											disabled={busy}
											onclick={() => (editing = '')}>{msg('back')}</button
										><button
											class="pa-primary"
											disabled={busy || !editRecipients.length || !editText.trim()}
											><Icon name="check" />{msg('approvals.edit.save')}</button
										>
									</div>
								</form>
							{:else if rejecting === a.id}
								<label class="pa-approval-reason"
									>{msg('approvals.reason')}<textarea class="field" rows="2" bind:value={reason}
									></textarea></label
								>
								<div class="pa-approval-actions">
									<button class="pa-button" disabled={busy} onclick={() => (rejecting = '')}
										>{msg('back')}</button
									><button class="pa-button" disabled={busy} onclick={() => reject(a)}
										><Icon name="close" />{msg('approvals.reject')}</button
									>
								</div>
							{:else}
								<div class="pa-approval-actions">
									<button class="pa-primary" disabled={busy} onclick={() => approve(a)}
										><Icon name="check" />{msg('approvals.approve')}</button
									><button
										class="pa-button"
										disabled={busy}
										onclick={() => {
											rejecting = a.id;
											reason = '';
										}}><Icon name="close" />{msg('approvals.reject')}</button
									>{#if mailToSend(a.job)}<button
											class="pa-button"
											disabled={busy}
											onclick={() => startEdit(a)}
											><Icon name="edit" />{msg('approvals.change')}</button
										>{:else if a.job && onselect}<button
											class="pa-button"
											disabled={busy}
											onclick={() => {
												const job = a.job;
												open = '';
												if (job) onselect?.(job);
											}}><Icon name="edit" />{msg('approvals.change')}</button
										>{/if}
								</div>
							{/if}
						{:else if a.state === 'expired'}<button
								class="pa-button"
								disabled={busy}
								onclick={() => requeue(a)}><Icon name="repeat" />{msg('approvals.requeue')}</button
							>{/if}
					</li>
				{/each}
			</ol>
		</div>
	</Dialog>
{/if}

<style>
	.pa-approvals-count {
		display: inline-block;
		min-width: 1.4em;
		margin-inline-start: 0.4em;
		padding: 0 0.4em;
		border-radius: 999px;
		background: var(--pa-accent);
		color: var(--pa-on-accent, var(--pa-background));
		font-size: 0.75em;
		text-align: center;
		vertical-align: middle;
	}
	.pa-approval-card {
		display: grid;
		gap: 0.75rem;
	}
	.pa-approval-list {
		display: grid;
		gap: 0.75rem;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.pa-approval-item {
		display: grid;
		gap: 0.4rem;
		padding: 0.75rem;
		border: 1px solid color-mix(in srgb, var(--pa-text) 14%, transparent);
		border-radius: 12px;
		overflow-wrap: anywhere;
	}
	.pa-approval-item.waits {
		color: var(--pa-muted);
		background: color-mix(in srgb, var(--pa-text) 5%, transparent);
	}
	.pa-approval-head {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
		align-items: center;
	}
	.pa-approval-tag {
		display: inline-flex;
		gap: 0.2rem;
		align-items: center;
	}
	.pa-approval-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
	}
	.pa-approval-reason {
		display: grid;
		gap: 0.3rem;
	}
	.pa-approval-edit {
		display: grid;
		gap: 0.5rem;
	}
	.pa-approval-edit label {
		display: grid;
		gap: 0.3rem;
	}
	.pa-approval-confirm ul {
		display: grid;
		gap: 0.4rem;
		margin: 0.4rem 0;
		padding-inline-start: 1.2rem;
	}
	.pa-approval-row {
		display: block;
		white-space: pre-wrap;
	}
	.pa-readable {
		white-space: pre-wrap;
	}
</style>
