<script lang="ts">
	import Icon from '#lib/components/Icon.svelte';
	import { levels, type Capability, type Level } from './api.ts';
	import { capTitle, msg, reason } from './labels.ts';
	import { isRead, levelOf, readingRights, readingState } from './reading.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	let {
		caps,
		rights,
		pending = false,
		onrights,
	}: {
		caps: Capability[];
		rights: Record<string, Level>;
		pending?: boolean;
		onrights: (rights: Record<string, Level>) => void;
	} = $props();
	const read = $derived(caps.filter(isRead));
	const state = $derived(readingState(caps, rights));
	const words = $derived(
		state.kind === 'mixed'
			? t('pa.read.mixed', {
					auto: state.counts.auto,
					ask: state.counts.ask,
					never: state.counts.never,
				})
			: t(state.kind === 'auto' ? 'pa.read.isAuto' : 'pa.read.isAsk'),
	);
</script>

{#if read.length}<section class="pa-reading" aria-labelledby="pa-reading-title">
		<h3 id="pa-reading-title"><Icon name="eye" />{t('pa.read.title')}</h3>
		<p class="pa-muted">{t('pa.read.note')}</p>
		<div class="pa-filterbar" role="group" aria-label={t('pa.read.title')}>
			{#each ['auto', 'ask'] as const as choice (choice)}<button
					aria-pressed={state.kind === choice}
					disabled={pending}
					onclick={() => onrights(readingRights(caps, rights, choice))}
					>{#if state.kind === choice}<Icon name="check" size={14} />{/if}{t(
						choice === 'auto' ? 'pa.read.auto' : 'pa.read.ask',
					)}</button
				>{/each}
		</div>
		<p class="pa-status pa-reading-state" role="status">
			<Icon name={state.kind === 'mixed' ? 'info' : 'check'} size={14} />{words}
		</p>
		<div class="pa-rights">
			{#each read as c (c.id)}
				<div class="pa-right-row">
					<span
						><b>{capTitle(c)}</b><small
							>{msg('effective')} · {msg(c.effective)}{reason(c) ? ' · ' + reason(c) : ''}</small
						></span
					>
					<select
						aria-label={capTitle(c)}
						value={levelOf(c, rights)}
						disabled={pending}
						onchange={(e) => onrights({ ...rights, [c.id]: e.currentTarget.value as Level })}
					>
						{#each levels as v}<option
								value={v}
								disabled={levels.indexOf(v) > levels.indexOf(c.ceiling)}>{msg(v)}</option
							>{/each}</select
					>
				</div>{/each}
		</div>
	</section>{/if}
