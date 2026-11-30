<script lang="ts">
	// 1.59 (PLAN §145, decision "Merkt selbst"): under an answer, small, what
	// the Agent kept in its memory – "Gemerkt: …" or "Aktualisiert: … (vorher
	// …)" – each with "Rückgängig". In words and with a symbol, never only
	// a colour; every text wraps whole.
	import Icon from '#lib/components/Icon.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import { jobOutput } from './sources.ts';
	import { changeMemory, deleteMemory, type Job } from './api.ts';
	type Kept = { id: string; text: string; old?: string };
	let { job }: { job: Job } = $props();
	const kept = $derived.by((): Kept[] => {
		const d = jobOutput(job)?.data as Record<string, unknown> | undefined;
		const list = Array.isArray(d?.remembered) ? (d.remembered as unknown[]) : [];
		return list.filter(
			(x): x is Kept =>
				!!x &&
				typeof x === 'object' &&
				typeof (x as Kept).id === 'string' &&
				typeof (x as Kept).text === 'string',
		);
	});
	let undone = $state<Record<string, boolean>>({});
	let busy = $state('');
	let error = $state('');
	async function undo(k: Kept) {
		busy = k.id;
		error = '';
		try {
			if (k.old) await changeMemory(k.id, k.old);
			else await deleteMemory(k.id);
			undone = { ...undone, [k.id]: true };
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			busy = '';
		}
	}
</script>

{#if kept.length}
	<ul class="pa-kept" aria-label={t('pa.kept.label' as MessageKey)}>
		{#each kept as k (k.id)}
			<li>
				<Icon name={undone[k.id] ? 'undo' : 'book'} size={14} />
				<span
					>{#if undone[k.id]}{t('pa.kept.undone' as MessageKey, {
							text: k.text,
						})}{:else if k.old}{t('pa.kept.updated' as MessageKey, {
							text: k.text,
							old: k.old,
						})}{:else}{t('pa.kept.added' as MessageKey, { text: k.text })}{/if}</span
				>
				{#if !undone[k.id]}<button
						type="button"
						class="pa-kept-undo"
						disabled={busy === k.id}
						onclick={() => void undo(k)}
						data-kept-undo>{t('pa.kept.undo' as MessageKey)}</button
					>{/if}
			</li>
		{/each}
		{#if error}<li class="pa-kept-error" role="alert">{error}</li>{/if}
	</ul>
{/if}

<style>
	.pa-kept {
		list-style: none;
		margin: 6px 0 0;
		padding: 0;
		display: grid;
		gap: 4px;
		font-size: 0.88em;
	}
	.pa-kept li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 8px;
	}
	.pa-kept span {
		overflow-wrap: break-word;
		min-width: 0;
	}
	.pa-kept-undo {
		border: 0;
		background: none;
		padding: 2px 0;
		color: var(--pa-accent-text, var(--accent-text, var(--accent)));
		font: inherit;
		text-decoration: underline;
		cursor: pointer;
	}
	.pa-kept-undo:disabled {
		opacity: 0.5;
	}
	.pa-kept-error {
		font-weight: 600;
	}
</style>
