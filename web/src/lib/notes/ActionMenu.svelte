<script lang="ts">
	import type { Snippet } from 'svelte';
	import ContextMenu from '#lib/components/ContextMenu.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import { moveFocus } from '#lib/components/menu.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	let {
		label,
		x,
		y,
		compact,
		onclose,
		children,
	}: {
		label: string;
		x: number;
		y: number;
		compact: boolean;
		onclose: () => void;
		children: Snippet;
	} = $props();
</script>

{#if compact}
	<Dialog title={label} surface="menu" dismiss {onclose}>
		<div
			class="actions"
			role="menu"
			aria-label={label}
			onkeydown={(e) => moveFocus(e.currentTarget as HTMLElement, e)}
			tabindex="-1"
		>
			{@render children()}
		</div>
		<button class="btn close-action" onclick={onclose}>{t('common.close')}</button>
	</Dialog>
{:else}
	<ContextMenu {label} {x} {y} {onclose}>
		<div class="actions" role="group">{@render children()}</div>
	</ContextMenu>
{/if}

<style>
	.actions {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.actions :global(button:not([hidden])) {
		display: flex;
		align-items: center;
		gap: 10px;
		width: 100%;
		min-height: 36px;
		padding: 6px 11px;
		border: 0;
		border-radius: 10px;
		background: transparent;
		color: var(--text);
		font: inherit;
		text-align: start;
		white-space: normal;
		cursor: pointer;
	}
	.actions :global(button:focus-visible),
	.actions :global(button:hover) {
		background: var(--chip);
	}
	.actions :global(button.danger) {
		color: var(--danger-text, var(--error-text));
	}
	.actions :global(button:disabled) {
		opacity: 0.45;
		cursor: default;
	}
	.actions :global(hr) {
		width: 100%;
		margin: 3px 0;
		border: 0;
		border-top: 1px solid var(--border);
	}
	.close-action {
		width: 100%;
		margin-top: 8px;
		min-height: 44px;
	}
	@media (pointer: coarse), (max-width: 619px) {
		.actions :global(button:not([hidden])) {
			min-height: 46px;
		}
	}
</style>
