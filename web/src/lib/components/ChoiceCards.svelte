<script lang="ts" generics="T extends string">
	// 1.44 (§127): one choice out of a few as cards with a check, like the
	// network of a VM ("Privat" / "Heimnetz"). A radio group: Tab enters it
	// once, the arrow keys move and choose. `grid` lays short cards side by
	// side (the templates of a new VM) with their symbol on a coloured tile.
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import { radioKeys } from '#lib/radio-group.ts';

	type Option = {
		value: T;
		title: string;
		desc?: string;
		icon?: IconName;
		/** Colour of the tile in `grid` cards. */
		tile?: string;
		disabled?: boolean;
	};
	type Props = {
		options: Option[];
		value: T;
		label: string;
		disabled?: boolean;
		grid?: boolean;
		onchange?: (value: T) => void;
	};
	let {
		options,
		value = $bindable(),
		label,
		disabled = false,
		grid = false,
		onchange,
	}: Props = $props();
	const known = $derived(options.some((option) => option.value === value));
	const firstFree = $derived(options.findIndex((option) => !option.disabled));
</script>

<!-- svelte-ignore a11y_interactive_supports_focus -->
<div class="cards" class:grid role="radiogroup" aria-label={label} onkeydown={radioKeys}>
	{#each options as option, i (option.value)}
		<button
			type="button"
			role="radio"
			class="card"
			aria-checked={value === option.value}
			tabindex={value === option.value || (!known && i === firstFree) ? 0 : -1}
			disabled={disabled || option.disabled}
			onclick={() => {
				if (value === option.value) return;
				value = option.value;
				onchange?.(option.value);
			}}
		>
			{#if grid && option.icon}<span class="tile" style:--tile={option.tile ?? '#0a84ff'}
					><Icon name={option.icon} size={18} fill /></span
				>{/if}
			<span class="text">
				<span class="title"
					>{#if !grid && option.icon}<Icon name={option.icon} size={16} />{/if}{option.title}</span
				>
				{#if option.desc}<span class="desc">{option.desc}</span>{/if}
			</span>
			<span class="check" aria-hidden="true"
				>{#if value === option.value}<Icon name="check" size={13} />{/if}</span
			>
		</button>
	{/each}
</div>

<style>
	.cards {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		min-width: 0;
	}
	.cards.grid {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(9.5rem, 1fr));
	}
	.card {
		position: relative;
		display: flex;
		align-items: center;
		gap: var(--space-3);
		width: 100%;
		min-height: 54px;
		padding: var(--space-3) var(--space-4);
		border: 1.5px solid transparent;
		border-radius: calc(16px * var(--radius-scale, 1));
		background: var(--ios-row, var(--surface));
		color: var(--text);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.card:hover:not(:disabled) {
		background: var(--ios-row-hover, var(--surface));
	}
	.card[aria-checked='true'] {
		border-color: var(--accent);
		background: color-mix(in srgb, var(--accent) 12%, var(--ios-row, var(--surface)));
	}
	.card:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.card:disabled {
		cursor: default;
		opacity: 0.6;
	}
	.grid .card {
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-2);
		padding: var(--space-3);
	}
	.text {
		display: flex;
		flex-direction: column;
		gap: 2px;
		flex: 1;
		min-width: 0;
	}
	.title {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		font-weight: 600;
		overflow-wrap: break-word;
	}
	/* On the tinted chosen card the grey would lose contrast: a step closer to the text. */
	.card[aria-checked='true'] .desc {
		color: color-mix(in srgb, var(--muted) 55%, var(--text));
	}
	.desc {
		color: var(--muted);
		font-size: var(--text-sm);
		overflow-wrap: break-word;
	}
	.tile {
		display: inline-grid;
		place-items: center;
		width: 30px;
		height: 30px;
		border-radius: 8.5px;
		color: #fff;
		background-color: var(--tile);
		background-image: linear-gradient(180deg, rgb(255 255 255 / 0.28), rgb(0 0 0 / 0.12));
	}
	/* The choice is not colour alone: the chosen card carries a check. */
	.check {
		display: grid;
		place-items: center;
		flex: none;
		width: 22px;
		height: 22px;
		border-radius: 50%;
		border: 1.5px solid var(--muted);
	}
	.card[aria-checked='true'] .check {
		border-color: var(--accent);
		background: var(--accent);
		color: var(--on-accent);
	}
	.grid .check {
		position: absolute;
		top: var(--space-3);
		right: var(--space-3);
	}
	@media (max-width: 760px), (pointer: coarse) {
		.card {
			min-height: 56px;
		}
	}
</style>
