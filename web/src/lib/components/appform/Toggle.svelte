<script lang="ts">
	// An on/off switch of the app form with its state as text beside it.
	import { t } from '#lib/i18n/index.svelte.ts';
	type Props = {
		checked: boolean;
		label: string;
		/** Text beside the switch; "On"/"Off" if left out. */
		text?: string;
		disabled?: boolean;
		onchange?: (checked: boolean) => void;
	};
	let { checked = $bindable(), label, text, disabled = false, onchange }: Props = $props();
</script>

<button
	type="button"
	class="toggle"
	role="switch"
	aria-checked={checked}
	aria-label={label}
	{disabled}
	onclick={() => {
		checked = !checked;
		onchange?.(checked);
	}}
	><span class="track" aria-hidden="true"><span class="knob"></span></span><span
		>{text ?? t(checked ? 'appform.on' : 'appform.off')}</span
	></button
>

<style>
	.toggle {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2-5);
		min-height: var(--control-height);
		padding: 0;
		background: none;
		border: 0;
		color: var(--text);
		font: inherit;
		font-size: var(--text-md);
		text-align: left;
		cursor: pointer;
	}
	.toggle:disabled {
		opacity: 0.55;
		cursor: default;
	}
	/* 1.46 (§127): the switch of iOS like everywhere else (ios.css,
	   input.switch) – the knob's place says the state, the word beside it too. */
	.track {
		position: relative;
		flex: none;
		width: 51px;
		height: 31px;
		border-radius: 999px;
		background: color-mix(in srgb, var(--text) 18%, transparent);
		transition: background 0.15s;
	}
	.knob {
		position: absolute;
		top: 2px;
		left: 2px;
		width: 27px;
		height: 27px;
		border-radius: 50%;
		background: #fff;
		box-shadow: 0 2px 6px rgb(0 0 0 / 0.3);
		transition: left 0.15s;
	}
	[aria-checked='true'] .track {
		background: #34c759;
	}
	[aria-checked='true'] .knob {
		left: 22px;
	}
	@media (prefers-reduced-motion: reduce) {
		.track,
		.knob {
			transition: none;
		}
	}
	.toggle:focus-visible {
		outline: 2px solid color-mix(in srgb, var(--text) 55%, transparent);
		outline-offset: 2px;
		border-radius: 999px;
	}
</style>
