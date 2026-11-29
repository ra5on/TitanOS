<script lang="ts">
	// 1.50 (§137): what a ping or a speed test measured, as cards under the
	// answer. The state is a symbol and a sentence, never only a colour.
	import Icon from '#lib/components/Icon.svelte';
	import { measureCard, type Measurement } from './measure.ts';
	let { items }: { items: Measurement[] } = $props();
	const cards = $derived(items.map(measureCard));
</script>

{#each cards as card, i (i)}<section
		class="pa-measure"
		data-kind={card.kind}
		data-state={card.state}
		aria-label={card.title}
	>
		<p class="pa-measure-head">
			<Icon name={card.kind === 'speedtest' ? 'activity' : 'heartbeat'} size={16} /><b
				>{card.title}</b
			>
		</p>
		<p class="pa-measure-say">
			<Icon
				name={card.state === 'good' ? 'check' : card.state === 'bad' ? 'close' : 'warning'}
				size={15}
			/><span>{card.sentence}</span>
		</p>
		{#if card.rows.length}<dl>
				{#each card.rows as row (row.label)}<div>
						<dt>{row.label}</dt>
						<dd>{row.value}</dd>
					</div>{/each}
			</dl>{/if}
	</section>{/each}

<style>
	.pa-measure {
		display: grid;
		gap: 6px;
		margin-top: 8px;
		padding: 10px 12px;
		border: 1px solid var(--pa-line);
		border-radius: 14px;
		background: var(--pa-card);
		color: var(--pa-text);
		min-width: 0;
		max-width: 34rem;
	}
	.pa-measure p {
		margin: 0;
		display: flex;
		align-items: flex-start;
		gap: 6px;
		min-width: 0;
	}
	.pa-measure p :global(svg) {
		flex: none;
		margin-top: 2px;
	}
	.pa-measure-say span {
		overflow-wrap: break-word;
		hyphens: manual;
	}
	[data-state='good'] .pa-measure-say :global(svg) {
		color: var(--pa-done, var(--pa-accent));
	}
	[data-state='bad'] .pa-measure-say :global(svg),
	[data-state='unknown'] .pa-measure-say :global(svg) {
		color: var(--pa-wait, var(--pa-text));
	}
	dl {
		margin: 0;
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(9.5rem, 1fr));
		gap: 6px 14px;
	}
	dl div {
		min-width: 0;
	}
	dt {
		font-size: 0.8em;
		color: var(--pa-muted);
	}
	dd {
		margin: 0;
		font-weight: 600;
		overflow-wrap: break-word;
	}
</style>
