<script lang="ts">
	import type { Snippet } from 'svelte';
	import ContextMenu from '#lib/components/ContextMenu.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import { focusFirstItem, moveFocus } from '#lib/components/menu.ts';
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
	/** The iOS keyboard shortens the visual viewport while the layout viewport
	 * and its fixed-position sheet can stay full-height. */
	function fitSheet(node: HTMLElement) {
		const sheet = node.closest('dialog'),
			view = window.visualViewport;
		if (!sheet || !view) return;
		function fit() {
			if (!sheet || !view) return;
			const inset = view.scale === 1 ? Math.max(0, innerHeight - view.offsetTop - view.height) : 0;
			sheet.style.marginBottom = inset + 'px';
			sheet.style.maxHeight = view.scale === 1 ? Math.max(0, view.height - 12) + 'px' : '';
		}
		fit();
		view.addEventListener('resize', fit);
		view.addEventListener('scroll', fit);
		return {
			destroy() {
				view.removeEventListener('resize', fit);
				view.removeEventListener('scroll', fit);
			},
		};
	}
</script>

{#if compact}
	<Dialog title={label} surface="menu" dismiss {onclose}>
		<div
			class="actions"
			use:fitSheet
			role="menu"
			aria-label={label}
			onfocus={(e) => {
				if (e.currentTarget.matches(':focus-visible')) focusFirstItem(e.currentTarget);
			}}
			onkeydown={(e) => {
				if (moveFocus(e.currentTarget, e))
					document.activeElement?.scrollIntoView({ block: 'nearest' });
			}}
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
	/* The sheet may focus the group on open. The visible focus belongs to an action. */
	.actions[role='menu']:focus {
		outline: none;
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
	.actions[role='menu'] :global(button:focus-visible) {
		outline: none;
		background: var(--chip);
		box-shadow: inset 3px 0 var(--accent);
	}
	@media (forced-colors: active) {
		.actions[role='menu'] :global(button:focus-visible) {
			outline: 2px solid Highlight;
			outline-offset: -2px;
		}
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
