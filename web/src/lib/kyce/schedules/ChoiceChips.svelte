<script lang="ts" generics="T extends string | number">
	// 1.95: a choice among a few as tappable chips in rows that wrap (never
	// a horizontal scroll): one (a radio group, the arrow keys move) or
	// several up to `max`.
	import { radioKeys } from '../../radio-group.ts';

	let {
		options,
		value = $bindable(),
		values = $bindable([]),
		label,
		multiple = false,
		max = 99,
		onfull,
	}: {
		options: { value: T; label: string }[];
		value?: T;
		values?: T[];
		label: string;
		multiple?: boolean;
		max?: number;
		/** Called when one more would pass `max`. */
		onfull?: () => void;
	} = $props();

	const known = $derived(options.some((o) => o.value === value));
	function toggle(v: T) {
		if (values.includes(v)) values = values.filter((x) => x !== v);
		else if (values.length >= max) onfull?.();
		else values = [...values, v];
	}
</script>

{#if multiple}
	<div class="chips" role="group" aria-label={label}>
		{#each options as o (o.value)}
			<button
				type="button"
				class="pick"
				class:on={values.includes(o.value)}
				aria-pressed={values.includes(o.value)}
				onclick={() => toggle(o.value)}>{o.label}</button
			>
		{/each}
	</div>
{:else}
	<!-- svelte-ignore a11y_interactive_supports_focus -->
	<div class="chips" role="radiogroup" aria-label={label} onkeydown={radioKeys}>
		{#each options as o, i (o.value)}
			<button
				type="button"
				role="radio"
				class="pick"
				class:on={value === o.value}
				aria-checked={value === o.value}
				tabindex={value === o.value || (!known && i === 0) ? 0 : -1}
				onclick={() => (value = o.value)}>{o.label}</button
			>
		{/each}
	</div>
{/if}

<style>
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1-5);
		min-width: 0;
	}
	.pick {
		min-height: 36px;
		padding: var(--space-1) var(--space-3);
		border: 1px solid var(--border);
		border-radius: 999px;
		background: transparent;
		color: var(--text);
		font: inherit;
		cursor: pointer;
		overflow-wrap: anywhere;
		text-align: center;
	}
	.pick:hover {
		background: color-mix(in srgb, var(--text) 7%, transparent);
	}
	.pick.on {
		border-color: var(--accent);
		background: var(--accent);
		color: var(--on-accent);
		font-weight: 600;
	}
	.pick:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	@media (max-width: 899px) {
		.pick {
			min-height: 44px;
		}
	}
</style>
