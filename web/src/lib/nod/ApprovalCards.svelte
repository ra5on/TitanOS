<script lang="ts">
	// 1.98 (owner 10.12.2026): where the rights of Nod say "Nachfragen", the
	// MCP call of Nod waits for the person; they confirm or decline here, in
	// every view of TitanOS (desktop, phone, page), not only in a settings
	// page. The notification of titand links to /?approval=<id>, which
	// brings that card to the front. The open approvals live in RAM on the
	// NAS (15 minutes); this asks every few seconds while TitanOS is open.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { api } from '#lib/api.ts';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';

	type Approval = { id: string; by?: string; tool?: string; summary?: string; expires?: string };
	let approvals = $state<Approval[]>([]),
		busy = $state(false),
		error = $state(''),
		hidden = $state<string[]>([]);

	let stopped = false;
	async function load() {
		try {
			const v = await api.get<{ approvals?: Approval[] }>('/kyce-app/approvals');
			approvals = (Array.isArray(v?.approvals) ? v.approvals : []).filter((a) => !!a?.id);
		} catch {
			// No right (a token, another node), an older NAS: no cards.
			approvals = [];
		}
	}
	$effect(() => {
		stopped = false;
		void load();
		const timer = setInterval(() => {
			if (!document.hidden) void load();
		}, 5000);
		const seen = () => !document.hidden && void load();
		document.addEventListener('visibilitychange', seen);
		return () => {
			stopped = true;
			clearInterval(timer);
			document.removeEventListener('visibilitychange', seen);
		};
	});
	// The link of the notification: that card first, shown again if hidden.
	const wanted = $derived(page.url.searchParams.get('approval') ?? '');
	$effect(() => {
		const id = wanted;
		// untrack: this writes `hidden`, which it must not depend on.
		untrack(() => {
			if (id && hidden.includes(id)) hidden = hidden.filter((x) => x !== id);
		});
	});
	const shown = $derived(
		approvals
			.filter((a) => !hidden.includes(a.id))
			.sort((a, b) => (a.id === wanted ? -1 : b.id === wanted ? 1 : 0)),
	);

	async function decide(a: Approval, approve: boolean) {
		busy = true;
		error = '';
		try {
			await api.post('/kyce-app/approvals/' + encodeURIComponent(a.id), { approve });
			approvals = approvals.filter((x) => x.id !== a.id);
			if (a.id === wanted) {
				const url = new URL(page.url.href);
				url.searchParams.delete('approval');
				void goto(url.pathname + url.search + url.hash, { replaceState: true });
			}
		} catch (e) {
			error = apiErrorText(e);
			if (!stopped) void load();
		} finally {
			busy = false;
		}
	}
	const who = (a: Approval) => (a.by === 'kyce' ? 'Kyce' : 'Nod');
	const until = (iso?: string) => {
		const d = iso ? new Date(iso) : null;
		return d && !isNaN(d.getTime())
			? t('nod198.approval.until', {
					time: d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' }),
				})
			: '';
	};
</script>

{#if shown.length}
	<section class="approvals" aria-label={t('nod198.approval.region')} data-approvals>
		{#each shown.slice(0, 3) as a (a.id)}
			<div
				class="card"
				role="alertdialog"
				aria-labelledby={'approval-' + a.id}
				data-approval={a.id}
			>
				<p class="title" id={'approval-' + a.id}>{t('nod198.approval.title', { who: who(a) })}</p>
				<p class="summary">{a.summary || a.tool || ''}</p>
				{#if until(a.expires)}<p class="muted small">{until(a.expires)}</p>{/if}
				{#if error}<p class="notice-error small" role="alert">{error}</p>{/if}
				<div class="actions">
					<button
						type="button"
						class="btn btn-primary"
						disabled={busy}
						onclick={() => void decide(a, true)}>{t('nod198.approval.approve')}</button
					>
					<button type="button" class="btn" disabled={busy} onclick={() => void decide(a, false)}
						>{t('nod198.approval.deny')}</button
					>
					<button
						type="button"
						class="btn"
						disabled={busy}
						onclick={() => (hidden = [...hidden, a.id])}>{t('nod198.approval.later')}</button
					>
				</div>
			</div>
		{/each}
		{#if shown.length > 3}<p class="more small">
				{t('nod198.approval.more', { count: String(shown.length - 3) })}
			</p>{/if}
	</section>
{/if}

<style>
	.approvals {
		position: fixed;
		z-index: 900;
		right: max(16px, env(safe-area-inset-right));
		top: calc(16px + env(safe-area-inset-top));
		width: min(400px, calc(100vw - 32px));
		max-height: calc(100dvh - 32px);
		overflow-y: auto;
		display: grid;
		gap: var(--space-2);
	}
	.card {
		display: grid;
		gap: var(--space-1-5);
		padding: var(--space-3) var(--space-4);
		border: 1px solid var(--border);
		border-radius: 14px;
		background: var(--surface);
		color: var(--text);
		box-shadow: var(--shadow-menu);
	}
	.card p {
		margin: 0;
	}
	.title {
		font-weight: 600;
	}
	.summary {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-top: var(--space-1);
	}
	.more {
		margin: 0;
		padding: var(--space-2) var(--space-3);
		border-radius: 10px;
		background: var(--surface);
	}
	@media (max-width: 560px) {
		.approvals {
			left: 16px;
			right: 16px;
			width: auto;
			top: auto;
			bottom: calc(16px + env(safe-area-inset-bottom));
		}
	}
</style>
