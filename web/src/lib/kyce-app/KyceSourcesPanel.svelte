<script lang="ts">
	// The panel as Mail, Calendar and Contacts embed it: their selection
	// (the sources of the former agent panel) becomes Kyce's context.
	import type { Source } from '#lib/personal-agent/api.ts';
	import KycePanel from './KycePanel.svelte';
	let {
		app,
		sources,
		phone = false,
		onclose,
	}: {
		app: 'mail' | 'calendar' | 'contacts';
		sources: Source[];
		phone?: boolean;
		onclose: () => void;
	} = $props();
	const ctx = $derived({
		from: app,
		items: sources.map((s) => ({ kind: s.kind, id: s.id, label: s.label, ref: s.ref })),
	});
</script>

<KycePanel {ctx} {phone} {onclose} />
