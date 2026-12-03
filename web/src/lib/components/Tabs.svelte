<script lang="ts" generics="T extends string">
	// Tabs above the content of a settings page. The page keeps the chosen
	// tab (often in ?tab=) and renders the content itself. The arrow keys,
	// Home and End move between the tabs (WAI-ARIA tabs, 1.03).
	import { tabKeys } from '#lib/radio-group.ts';
	let {
		tabs,
		value,
		label,
		onchange,
	}: {
		tabs: { id: T; label: string; badge?: string | number }[];
		value: T;
		label: string;
		onchange: (id: T) => void;
	} = $props();
	// One Tab stop for the row (1.03): the chosen tab, or the first when none is.
	const known = $derived(tabs.some((tab) => tab.id === value));
</script>

<!-- svelte-ignore a11y_interactive_supports_focus -->
<div class="tabs" role="tablist" aria-label={label} onkeydown={tabKeys}>
	{#each tabs as tab, i (tab.id)}
		<button
			class="btn"
			type="button"
			role="tab"
			aria-selected={value === tab.id}
			tabindex={value === tab.id || (!known && i === 0) ? 0 : -1}
			data-tab={tab.id}
			onclick={() => onchange(tab.id)}
			>{tab.label}{#if tab.badge !== undefined && tab.badge !== ''}<span class="badge"
					>{tab.badge}</span
				>{/if}</button
		>
	{/each}
</div>

<style>
	/* 1.42 (§127): tabs as an iOS segmented control – pills in a filled
	   track; the chosen one is lifted (fill, shadow, bold), not only coloured. */
	.tabs {
		display: inline-flex;
		flex-wrap: wrap;
		gap: 2px;
		padding: 3px;
		border-radius: 999px;
		background: var(--ios-fill, color-mix(in srgb, var(--text) 10%, transparent));
		max-width: 100%;
	}
	.tabs button {
		border: 0;
		border-radius: 999px;
		min-height: 34px;
		padding: 0 var(--space-3);
		gap: var(--space-1-5);
		background: none;
		/* The text colour itself: muted text on the filled track stayed under
		   4.5:1 (test-ui-contrast); the chosen tab stands out by its fill. */
		color: var(--text);
		font-weight: 500;
	}
	.tabs button:hover:not([aria-selected='true']) {
		color: var(--text);
		background: color-mix(in srgb, var(--text) 6%, transparent);
	}
	.tabs [aria-selected='true'] {
		color: var(--text);
		font-weight: 600;
		background: color-mix(in srgb, var(--text) 16%, transparent);
		box-shadow:
			inset 0 1px 0 color-mix(in srgb, #fff 14%, transparent),
			0 2px 8px rgb(0 0 0 / 0.22);
	}
	.badge {
		font-size: var(--text-xs);
		padding: 1px var(--space-1-5);
		border-radius: 999px;
		background: var(--border);
		color: var(--text);
	}
	@media (max-width: 760px) {
		.tabs {
			display: flex;
			flex-wrap: nowrap;
			overflow-x: auto;
		}
		.tabs button {
			white-space: nowrap;
			padding: 0 var(--space-2);
		}
	}
	/* 1.81 (mobile review): by touch every tab is at least 44 px high. */
	@media (pointer: coarse) {
		.tabs button {
			min-height: 44px;
		}
	}
</style>
