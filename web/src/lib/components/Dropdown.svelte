<script lang="ts">
	import type { Snippet } from 'svelte';
	import { tick } from 'svelte';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import { focusFirstItem, moveFocus } from './menu.ts';
	import './menu.css';
	import { phoneView } from '#lib/desktop/mode.svelte.ts';
	import { swipeDown } from './sheet.ts';

	type Props = {
		/** Accessible name of the button and of the panel. */
		label: string;
		/** Visible text next to the icon; without it the button shows only the icon. */
		text?: string;
		icon?: IconName;
		/** A menu of actions (arrow keys move between them) or a small panel with fields. */
		kind?: 'menu' | 'panel';
		align?: 'left' | 'right';
		/** On narrow screens only the icon is shown. */
		compact?: boolean;
		disabled?: boolean;
		/** 1.43: own content of the button (the jobs pill); replaces icon and text. */
		trigger?: Snippet;
		/** Extra classes for the button and for the panel. */
		buttonClass?: string;
		panelClass?: string;
		children: Snippet<[() => void]>;
	};
	let {
		label,
		text,
		icon,
		kind = 'menu',
		align = 'left',
		compact = false,
		disabled = false,
		trigger,
		buttonClass = '',
		panelClass = '',
		children,
	}: Props = $props();

	let open = $state(false);
	let root: HTMLElement | undefined = $state();
	let button: HTMLButtonElement | undefined = $state();
	let panel: HTMLElement | undefined = $state();
	let left = $state(0),
		top = $state(0);

	async function toggle(last = false) {
		if (open) return close();
		open = true;
		await tick();
		// The top layer keeps the panel outside clipped tiles, and its glass
		// blurs the page instead of only the tile it was opened from.
		panel?.showPopover();
		place();
		if (kind === 'menu') focusFirstItem(panel);
		if (kind === 'menu' && last) moveFocus(panel, new KeyboardEvent('keydown', { key: 'End' }));
	}
	let maxHeight = $state(0);
	// Under the button, or above it when there is no room below; always on
	// screen. 1.43: the panel never reaches past the window – it is as high
	// as the room on its side allows and scrolls inside (the jobs list grows
	// while it is open).
	function place() {
		if (!button || !panel) return;
		const rect = button.getBoundingClientRect();
		const width = panel.getBoundingClientRect().width;
		const height = panel.scrollHeight;
		const below = window.innerHeight - rect.bottom - 12;
		const above = rect.top - 12;
		const up = below < height && above > below;
		maxHeight = Math.max(120, Math.floor(up ? above : below));
		const start = align === 'right' ? rect.right - width : rect.left;
		left = Math.max(8, Math.min(start, window.innerWidth - width - 8));
		top = up ? Math.max(8, rect.top - 4 - Math.min(height, maxHeight)) : rect.bottom + 4;
	}
	// The content changes while the panel is open: place it again.
	$effect(() => {
		if (!open || !panel || typeof MutationObserver === 'undefined') return;
		const content = panel;
		let frame = 0;
		const observer = new MutationObserver(() => {
			cancelAnimationFrame(frame);
			frame = requestAnimationFrame(place);
		});
		observer.observe(content, { childList: true, subtree: true, characterData: true });
		return () => {
			cancelAnimationFrame(frame);
			observer.disconnect();
		};
	});
	// Follow the button while the page or a list around it scrolls.
	$effect(() => {
		if (!open) return;
		const follow = () => place();
		window.addEventListener('scroll', follow, true);
		window.addEventListener('resize', follow);
		return () => {
			window.removeEventListener('scroll', follow, true);
			window.removeEventListener('resize', follow);
		};
	});
	/**
	 * `inside`: back to the button when the focus was in the panel (a chosen
	 * item, 1.03) – it would fall to nothing when the panel goes. A dialog
	 * the item opens takes it from there and gives it back to the button.
	 */
	function close(focus: boolean | 'inside' = false) {
		const active = document.activeElement;
		const inside = !!panel && (panel.contains(active) || active === document.body || !active);
		open = false;
		if (focus === true || (focus === 'inside' && inside)) button?.focus({ preventScroll: true });
	}
	function keys(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.preventDefault();
			event.stopPropagation();
			return close(true);
		}
		// WAI-ARIA menu button: Tab leaves the menu and goes on from the button.
		if (event.key === 'Tab' && kind === 'menu') return close(true);
		if (kind === 'menu') moveFocus(panel, event);
	}
	// Arrow down or up on the closed button opens the menu at its first or last item.
	function buttonKeys(event: KeyboardEvent) {
		if (kind !== 'menu' || open || (event.key !== 'ArrowDown' && event.key !== 'ArrowUp')) return;
		event.preventDefault();
		void toggle(event.key === 'ArrowUp');
	}
</script>

<svelte:window
	onpointerdown={(event) => open && !root?.contains(event.target as Node) && close()}
/>

<div class="dropdown" bind:this={root}>
	<button
		type="button"
		class="btn {buttonClass}"
		class:icon-only={!text && !trigger}
		class:compact={compact && !!icon}
		bind:this={button}
		{disabled}
		aria-label={label}
		title={label}
		aria-haspopup={kind === 'menu' ? 'menu' : 'true'}
		aria-expanded={open}
		onclick={() => toggle()}
		onkeydown={buttonKeys}
	>
		{#if trigger}{@render trigger()}{:else if icon}<Icon name={icon} size={16} />{/if}
		{#if text && !trigger}<span class="text">{text}</span><span class="chevron"
				><Icon name="chevronDown" size={14} /></span
			>{/if}
	</button>
	{#if open}
		<div
			class="dropdown-panel floating-menu {panelClass}"
			class:panel={kind === 'panel'}
			popover="manual"
			style:left="{left}px"
			style:top="{top}px"
			style:max-height={maxHeight ? `${maxHeight}px` : undefined}
			bind:this={panel}
			role={kind === 'menu' ? 'menu' : 'group'}
			aria-label={label}
			tabindex="-1"
			onkeydown={keys}
			use:swipeDown={{ close: () => close(true), enabled: phoneView }}
		>
			{@render children(() => close('inside'))}
		</div>
	{/if}
</div>

<style>
	.dropdown {
		position: relative;
		flex: none;
	}
	.icon-only {
		width: 2.375rem;
		padding: 0;
		justify-content: center;
	}
	.dropdown-panel {
		position: fixed;
		inset: auto;
		margin: 0;
		min-width: 14rem;
		max-width: min(22rem, calc(100vw - 32px));
		max-height: calc(100dvh - 16px);
		overflow: auto;
		display: flex;
		flex-direction: column;
		padding: var(--space-1-5);
		/* Surface from .floating-menu (app.css). */
	}
	.dropdown-panel.panel {
		gap: var(--space-2-5);
		padding: var(--space-3);
	}
	.chevron {
		display: inline-flex;
	}
	@media (max-width: 760px) {
		.icon-only,
		.compact {
			width: 2.75rem;
			padding: 0;
			justify-content: center;
		}
		.compact .text,
		.compact .chevron {
			display: none;
		}
	}
</style>
