<script lang="ts">
	// 1.44 (§127): a number set with − and + like in the settings of iOS –
	// round buttons, the value between them. The page owns the value and the
	// steps; this only draws them. `children` replaces the shown value (a
	// field to type a size into).
	import type { Snippet } from 'svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';

	type Props = {
		/** Names the group and its two buttons for screen readers. */
		label: string;
		/** The value as it is shown ("2 Kerne", "30 Min."). */
		value: string;
		ondown: () => void;
		onup: () => void;
		canDown?: boolean;
		canUp?: boolean;
		disabled?: boolean;
		children?: Snippet;
	};
	let {
		label,
		value,
		ondown,
		onup,
		canDown = true,
		canUp = true,
		disabled = false,
		children,
	}: Props = $props();
</script>

<span class="stepper" role="group" aria-label={label}>
	<button
		type="button"
		class="step-btn"
		aria-label={t('vmhw.less', { name: label })}
		disabled={disabled || !canDown}
		onclick={ondown}><Icon name="minus" size={16} /></button
	>
	{#if children}{@render children()}{:else}<output class="step-value" aria-live="polite"
			>{value}</output
		>{/if}
	<button
		type="button"
		class="step-btn"
		aria-label={t('vmhw.more', { name: label })}
		disabled={disabled || !canUp}
		onclick={onup}><Icon name="plus" size={16} /></button
	>
</span>

<style>
	.stepper {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		flex: none;
	}
	.step-btn {
		display: grid;
		place-items: center;
		width: 36px;
		height: 36px;
		padding: 0;
		border: 0;
		border-radius: 50%;
		background: var(--ios-fill, var(--chip));
		color: var(--text);
		cursor: pointer;
	}
	.step-btn:hover:not(:disabled) {
		background: var(--ios-fill-hover, var(--chip));
	}
	.step-btn:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.step-btn:disabled {
		opacity: 0.35;
		cursor: default;
	}
	.step-value {
		min-width: 5.5em;
		text-align: center;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	/* Every target by touch is at least 44 px (PLAN 87). */
	@media (max-width: 760px), (pointer: coarse) {
		.step-btn {
			width: 44px;
			height: 44px;
		}
	}
</style>
