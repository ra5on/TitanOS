<script lang="ts">
	// 2.01: Nod updates moved from Einstellungen › Updates to the App-Center
	// (they come from the App Store). Shown where an account has a Nod.
	import { api } from '../api.ts';
	import { t } from '../i18n/index.svelte.ts';
	import SettingGroup from '../components/settings/SettingGroup.svelte';
	import SettingRow from '../components/settings/SettingRow.svelte';

	type Info = { available?: boolean; accounts?: unknown[] };
	let shown = $state(false);
	$effect(() => {
		api.get<Info>('/nod').then(
			(v) => (shown = !!v?.available && Array.isArray(v.accounts) && v.accounts.length > 0),
			() => (shown = false),
		);
	});
</script>

{#if shown}
	<SettingGroup
		id="nod-updates"
		title={t('nod198.channel.title')}
		desc={t('nod198.channel.updatesMoved')}
	>
		<SettingRow icon="box" title={t('nod198.channel.openAppCenter')} href="/apps#nod" />
	</SettingGroup>
{/if}
