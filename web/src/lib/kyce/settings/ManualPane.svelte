<script lang="ts">
	// 1.95: Kyce's manual inside Kyce (docs/KYCE.md "Handbuch"): what Kyce
	// can do, which rights apply, examples – German and English from the
	// translation files, as Markdown (the answers' renderer: no HTML).
	import SettingGroup from '../../components/settings/SettingGroup.svelte';
	import { t, type MessageKey } from '../../i18n/index.svelte.ts';
	import { renderAnswer } from '../markdown.ts';
	import { MANUAL_SECTIONS } from './manual.ts';

	const title = (id: string) => t(('kyceapp.manual.' + id + '.title') as MessageKey);
	const body = (id: string) => t(('kyceapp.manual.' + id + '.body') as MessageKey);
</script>

<div class="manual" data-kyce-manual>
	<p class="muted">{t('kyceapp.manual.intro')}</p>
	<nav aria-label={t('kyceapp.manual.toc')}>
		<ul class="toc">
			{#each MANUAL_SECTIONS as id (id)}
				<li><a href={'#kyce-manual-' + id}>{title(id)}</a></li>
			{/each}
		</ul>
	</nav>
	{#each MANUAL_SECTIONS as id (id)}
		<SettingGroup id={'kyce-manual-' + id} title={title(id)}>
			<div class="text">{@html renderAnswer(body(id))}</div>
		</SettingGroup>
	{/each}
</div>

<style>
	.manual {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
	}
	.manual p {
		margin: 0;
	}
	.toc {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.toc a {
		color: var(--accent);
		overflow-wrap: anywhere;
	}
	.text {
		line-height: 1.55;
		overflow-wrap: anywhere;
		min-width: 0;
	}
	.text :global(:is(p, ul, ol)) {
		margin: 0 0 0.6rem;
	}
	.text :global(> :last-child) {
		margin-bottom: 0;
	}
	.text :global(li + li) {
		margin-top: 0.3rem;
	}
</style>
