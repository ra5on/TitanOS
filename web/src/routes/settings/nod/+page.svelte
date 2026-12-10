<script lang="ts">
	// Einstellungen › Nod (1.98, owner 10.12.2026, docs/NOD.md "Rechte"): what
	// the person's own Nod may do at the NAS over MCP, and for administrators
	// the updates of Nod from the signed channel. The approvals Nod waits for
	// appear as cards in every view (ApprovalCards in +layout.svelte).
	import PageHead from '#lib/components/PageHead.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import NodChannel from '#lib/nod/NodChannel.svelte';
	import NodDesktop from '#lib/nod/NodDesktop.svelte';
	import NodRightsMine from '#lib/nod/NodRightsMine.svelte';
	import { session } from '#lib/session.svelte.ts';

	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));
</script>

<PageHead title={t('nod198.title')}>
	<p class="muted">{t('nod198.intro')}</p>
</PageHead>

<NodRightsMine />

<!-- 2.01: Nod's desktop app, the own account only. -->
<NodDesktop group />

{#if admin}<NodChannel group />{/if}
