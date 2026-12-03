<script lang="ts">
	// A modal window. Escape and "Cancel" close it unless `locked` (work in progress).
	// PLAN 87: on the phone it comes up from the bottom as a sheet with large
	// targets; a swipe down closes it like Escape.
	import type { Snippet } from 'svelte';
	import { phoneView } from '#lib/desktop/mode.svelte.ts';
	import { swipeDown } from './sheet.ts';

	type Props = {
		title: string;
		locked?: boolean;
		wide?: boolean;
		maxWidth?: number;
		/** "menu" for pop-ups that act as a menu (command palette): menu glass values. */
		surface?: 'dialog' | 'menu';
		onrequestclose?: () => void;
		onclose: () => void;
		/**
		 * A tap or click beside the window closes it, like Escape. For windows
		 * that only show something (the notifications); never for one that
		 * asks before something is changed.
		 */
		dismiss?: boolean;
		children: Snippet;
	};
	let {
		title,
		locked = false,
		wide = false,
		maxWidth,
		surface = 'dialog',
		onrequestclose,
		onclose,
		dismiss = false,
		children,
	}: Props = $props();

	let dialog: HTMLDialogElement;
	const id = $props.id();
	const sheet = phoneView();

	/** The swipe down asks like Escape: a locked dialog stays, a page with its own question is asked. */
	function swipedAway() {
		if (locked) return;
		if (onrequestclose) onrequestclose();
		else dialog.close();
	}

	$effect(() => {
		// Durchsicht 102: most dialogs close by leaving the page (`{#if}`), not
		// with dialog.close(); the browser then gives the focus back to nothing.
		// What had it before gets it back, unless something else took it.
		const opener = document.activeElement;
		dialog.showModal();
		return () => {
			if (!(opener instanceof HTMLElement)) return;
			queueMicrotask(() => {
				const now = document.activeElement;
				if (opener.isConnected && (!now || now === document.body))
					opener.focus({ preventScroll: true });
			});
		};
	});

	// 1.81 (mobile review: "Speichern" and "Abbrechen" scrolled away in 5
	// dialogs upright and 11 sideways): the row of .dialog-actions stays at the
	// bottom of the window while the content scrolls above it. Its backing only
	// shows while the content is longer than the window, so a short dialog
	// looks as before.
	let overflows = $state(false);
	$effect(() => {
		const check = () => {
			overflows = dialog.scrollHeight > dialog.clientHeight + 1;
		};
		check();
		// Without it (the component tests' DOM) the buttons only stay sticky.
		if (typeof ResizeObserver === 'undefined') return;
		const sizes = new ResizeObserver(check);
		const watch = () => {
			sizes.observe(dialog);
			for (const child of dialog.children) sizes.observe(child);
		};
		const parts = new MutationObserver(() => {
			watch();
			check();
		});
		watch();
		parts.observe(dialog, { childList: true });
		return () => {
			sizes.disconnect();
			parts.disconnect();
		};
	});

	// Beside the window is the backdrop: a click there reaches the dialog
	// itself, outside of its box.
	function beside(event: MouseEvent) {
		if (!dismiss || locked || event.target !== dialog) return;
		const box = dialog.getBoundingClientRect();
		const inside =
			event.clientX >= box.left &&
			event.clientX <= box.right &&
			event.clientY >= box.top &&
			event.clientY <= box.bottom;
		if (inside) return;
		if (onrequestclose) onrequestclose();
		else dialog.close();
	}

	// Escape is answered here: browsers close a dialog at the second Escape in
	// a row even when "cancel" was refused – a locked dialog (work in
	// progress) must stay.
	function keydown(event: KeyboardEvent) {
		if (event.key !== 'Escape' || event.defaultPrevented) return;
		if (locked) event.preventDefault();
		else if (onrequestclose) {
			event.preventDefault();
			onrequestclose();
		}
	}
	function cancel(event: Event) {
		if (locked) event.preventDefault();
		else if (onrequestclose) {
			event.preventDefault();
			onrequestclose();
		}
	}
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -- Escape closes it from the keyboard -->
<dialog
	bind:this={dialog}
	class="tile"
	class:wide
	class:as-menu={surface === 'menu'}
	class:sheet
	class:overflows
	data-overflows={overflows ? '' : undefined}
	style:max-width={maxWidth ? `${Math.max(320, Math.min(1400, maxWidth))}px` : undefined}
	aria-labelledby="{id}-title"
	{onclose}
	oncancel={cancel}
	onkeydown={keydown}
	onclick={beside}
	use:swipeDown={{ close: swipedAway, enabled: () => sheet && !locked }}
>
	{#if sheet}<span class="grip" aria-hidden="true"></span>{/if}
	<h2 id="{id}-title">{title}</h2>
	{@render children()}
</dialog>

<style>
	dialog {
		width: calc(100% - 32px);
		max-width: 520px;
		max-height: calc(100dvh - 32px);
		padding: var(--tile-pad);
		overflow-y: auto;
		scrollbar-width: thin;
		scrollbar-color: var(--muted) transparent;
		/* Surface per Settings › Appearance › Menus and windows (app.css). */
		background: var(--dialog-bg);
		border-color: var(--dialog-border);
		-webkit-backdrop-filter: var(--dialog-backdrop);
		backdrop-filter: var(--dialog-backdrop);
		color: var(--text);
		box-shadow: var(--dialog-shadow);
	}
	dialog.as-menu {
		background: var(--menu-bg);
		border-color: var(--menu-border);
		-webkit-backdrop-filter: var(--menu-backdrop);
		backdrop-filter: var(--menu-backdrop);
		box-shadow: var(--menu-shadow);
	}
	dialog.wide {
		max-width: 760px;
	}
	dialog[open] {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	dialog::backdrop {
		background: var(--overlay);
	}
	h2 {
		font-size: var(--text-lg);
		font-weight: 600;
	}
	dialog :global(.dialog-actions) {
		display: flex;
		flex-wrap: wrap;
		justify-content: flex-end;
		gap: var(--space-2);
	}
	/* 1.81: the actions stay at the bottom of the window; the content scrolls
	   above them. A plate behind them (the window's surface, blurred like the
	   window) covers the content passing below and reaches over the window's
	   padding at the sides and the bottom (on the phone with the home
	   indicator's room), so nothing shows beneath the buttons. */
	dialog {
		--dialog-pad-bottom: var(--tile-pad);
	}
	dialog :global(.dialog-actions) {
		position: sticky;
		bottom: 0;
		z-index: 1;
	}
	dialog.overflows :global(.dialog-actions) {
		padding-top: var(--space-3);
	}
	dialog.overflows :global(.dialog-actions)::before {
		content: '';
		position: absolute;
		z-index: -1;
		inset: 0 calc(-1 * var(--tile-pad)) calc(-1 * var(--dialog-pad-bottom));
		border-top: 1px solid var(--dialog-border, var(--border));
		/* Opaque: the window's glass over its solid surface (glass alone let
		   the text below show through). */
		--plate: var(--dialog-actions-bg, var(--dialog-bg));
		background: linear-gradient(var(--plate), var(--plate)), var(--surface);
		-webkit-backdrop-filter: var(--dialog-backdrop);
		backdrop-filter: var(--dialog-backdrop);
	}
	dialog.as-menu.overflows :global(.dialog-actions)::before {
		--plate: var(--menu-bg);
	}
	/* The dangerous action stands left of "Cancel". Only the picture moves:
	   in the markup "Cancel" stays first, so it gets the focus and Tab
	   reaches it before the action. */
	dialog :global(.dialog-actions > :is(.btn-danger, .btn-warn)) {
		order: -1;
	}
	dialog :global(.confirm) {
		display: flex;
		align-items: flex-start;
		gap: var(--space-2-5);
		font-size: var(--text-md);
	}
	dialog :global(.confirm input) {
		width: 18px;
		height: 18px;
		flex: none;
		margin: 2px 0 0;
	}
	/* PLAN 87: the phone's sheet – at the bottom, across the width, large targets. */
	dialog.sheet {
		width: 100%;
		max-width: 640px !important;
		max-height: 90dvh;
		margin: auto auto 0;
		--dialog-pad-bottom: calc(var(--tile-pad) + env(safe-area-inset-bottom));
		padding: var(--space-2) var(--tile-pad) var(--dialog-pad-bottom);
		border-radius: 20px 20px 0 0;
		border-bottom: 0;
		overscroll-behavior: contain;
	}
	/* 1.81: with the keyboard open the sheet stands on it, as high as what
	   can be seen (lib/desktop/keyboard.svelte.ts); the home indicator is
	   behind the keyboard then. */
	:global(:root[data-keyboard]) dialog.sheet {
		--dialog-pad-bottom: var(--tile-pad);
		margin-bottom: var(--phone-keyboard, 0px);
		max-height: calc(100dvh - var(--phone-keyboard, 0px) - var(--space-2));
	}
	/* Comes up from the bottom with the effect "Knopfdruck und Menüs" (micro), never with reduced motion. */
	dialog.sheet[open] {
		animation: none;
	}
	:global(:root[data-fx-micro='on']) dialog.sheet[open] {
		animation: sheet-up 0.22s cubic-bezier(0.2, 0.8, 0.2, 1);
	}
	@keyframes sheet-up {
		from {
			transform: translateY(100%);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		:global(:root[data-fx-micro='on']) dialog.sheet[open] {
			animation: none;
		}
	}
	.grip {
		align-self: center;
		flex: none;
		width: 40px;
		height: 5px;
		margin-bottom: calc(-1 * var(--space-2));
		border-radius: 3px;
		background: color-mix(in srgb, var(--text) 35%, transparent);
	}
	dialog.sheet :global(.dialog-actions > *) {
		flex: 1 1 auto;
		min-height: 48px;
	}
	@media (max-width: 760px) {
		dialog {
			width: calc(100% - 16px);
			max-height: calc(100dvh - 16px);
			overflow-x: hidden;
		}
		dialog :global(.dialog-actions) {
			flex-wrap: wrap;
		}
		dialog :global(.dialog-actions > *) {
			flex: 1 1 auto;
		}
	}
</style>
