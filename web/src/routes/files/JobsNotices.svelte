<script lang="ts">
	// 1.43: a job that ended while the page watched says so in one line above
	// the list – with "Zielordner öffnen" – instead of a block at the bottom.
	import Icon from '#lib/components/Icon.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { FilesPage } from './files-page.svelte.ts';
	import { jobTitle, withErrors } from './file-jobs.svelte.ts';

	let { p }: { p: FilesPage } = $props();
	const place = (root: string, dir: string) =>
		[p.safeRoots.find((r) => r.id === root)?.name ?? root, ...dir.split('/').filter(Boolean)].join(
			' › ',
		);
</script>

{#each p.jobs.notices as notice (notice.id)}
	{@const ok = notice.state === 'done' && !withErrors(notice)}
	<div class="notice" class:problem={!ok} role="status">
		<Icon name={ok ? 'check' : 'info'} size={16} />
		<span class="text"
			><strong
				>{t(
					withErrors(notice)
						? 'files.operationPartial'
						: notice.state === 'done'
							? 'files.operationDone'
							: 'files.operationFailed',
				)}</strong
			>
			<span class="muted">{jobTitle(notice)} · {place(notice.to, notice.dir)}</span></span
		>
		<button class="btn" onclick={() => p.open(notice.to, notice.dir)}
			>{t('files.openDestination')}</button
		>
		<button
			class="btn icon"
			aria-label={t('files.dismissCompletion')}
			onclick={() => p.jobs.dismiss(notice.id)}><Icon name="close" size={14} /></button
		>
	</div>
{/each}

<style>
	.notice {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-2-5);
		margin: var(--space-2) var(--space-3) 0;
		padding: var(--space-2) var(--space-3);
		background: var(--ios-row);
		border-radius: var(--ios-radius);
	}
	.notice.problem {
		background: var(--warn-bg);
		color: var(--warn-text);
	}
	.notice.problem .muted {
		color: inherit;
	}
	.text {
		flex: 1 1 14rem;
		min-width: 0;
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-2);
		overflow-wrap: break-word;
	}
	.icon {
		width: 2rem;
		padding: 0;
		justify-content: center;
	}
</style>
