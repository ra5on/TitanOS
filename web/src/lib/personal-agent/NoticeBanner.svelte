<script lang="ts">
	// 1.83 (AP J): reminders, alarms, approvals and failures in the open
	// Agent window, in addition to the push; each stays until acknowledged
	// (notices.ts). The kind is named in words and by its symbol, never by
	// colour alone.
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import type { Delivery } from './api.ts';
	import { msg } from './labels.ts';
	import { pendingNotices, readAcknowledged, saveAcknowledged } from './notices.ts';

	let { notices = [], onopen }: { notices?: Delivery[]; onopen?: (link: string) => void } =
		$props();
	let acknowledged = $state(readAcknowledged());
	const shown = $derived(pendingNotices(notices, acknowledged));
	const icons: Record<string, IconName> = {
		reminder: 'clock',
		alarm: 'warning',
		approval: 'shield',
		failure: 'info',
	};
	function ack(id: string) {
		acknowledged = [...acknowledged, id];
		saveAcknowledged(acknowledged);
	}
	function when(at: string): string {
		return new Date(at).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
	}
</script>

{#if shown.length}
	<section class="pa-notices" aria-label={msg('notice.banners')}>
		{#each shown as n (n.id)}
			<div class="pa-notice" role="alert" data-kind={n.kind}>
				<Icon name={icons[n.kind] ?? 'bell'} />
				<div class="pa-notice-text">
					<b>{msg('notice.kind.' + n.kind)}</b>
					<span>{n.body}</span>
					<small>{when(n.at)}</small>
				</div>
				<div class="pa-notice-actions">
					{#if n.link && onopen}<button
							class="pa-link"
							onclick={() => {
								ack(n.id);
								onopen(n.link ?? '');
							}}>{msg('notice.open')}</button
						>{/if}
					<button
						class="pa-icon"
						aria-label={msg('notice.ack')}
						title={msg('notice.ack')}
						onclick={() => ack(n.id)}><Icon name="check" /></button
					>
				</div>
			</div>
		{/each}
	</section>
{/if}
