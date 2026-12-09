<script lang="ts">
	// 1.95: a date or a time chosen with a tap: the button shows it in the
	// language of the page ("Do., 10.12.2026", "07:30 Uhr") and opens the
	// browser's own picker of a hidden input – no typing, no format of the
	// browser's locale.
	import Icon from '../../components/Icon.svelte';

	let {
		type,
		value = $bindable(''),
		label,
		text,
		min,
	}: {
		type: 'date' | 'time';
		value: string;
		label: string;
		/** The value in words (or what to choose when there is none). */
		text: string;
		min?: string;
	} = $props();

	let input = $state<HTMLInputElement>();
	function open() {
		const el = input;
		if (!el) return;
		try {
			el.showPicker();
		} catch {
			el.focus();
			el.click();
		}
	}
</script>

<div class="pickfield">
	<span class="label">{label}</span>
	<button type="button" class="btn pickbtn" onclick={open} aria-label={label + ': ' + text}>
		<span class="text">{text}</span>
		<Icon name={type === 'time' ? 'clock' : 'calendar'} size={16} />
	</button>
	<input
		bind:this={input}
		class="hidden-input"
		{type}
		{min}
		bind:value
		tabindex="-1"
		aria-hidden="true"
		step={type === 'time' ? 60 : undefined}
	/>
</div>

<style>
	.pickfield {
		position: relative;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		min-width: 0;
	}
	.pickbtn {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
		min-height: 40px;
		width: 100%;
		text-align: left;
	}
	.text {
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.hidden-input {
		position: absolute;
		left: 0;
		bottom: 0;
		width: 1px;
		height: 1px;
		opacity: 0;
		pointer-events: none;
		border: 0;
		padding: 0;
	}
	@media (max-width: 899px) {
		.pickbtn {
			min-height: 44px;
		}
	}
</style>
