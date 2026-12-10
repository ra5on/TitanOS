<script lang="ts">
	// 2.01 (owner 10.12.2026: Nod updates through the App Store): Nod in the
	// App-Center for administrators: the version installed and the one the
	// App Store offers, "Auf Nod x aktualisieren" (a copy of every Nod's
	// database first), the nightly update (off by default), and where Nod is
	// switched on: per account in the user management.
	import { api } from '../api.ts';
	import { t } from '../i18n/index.svelte.ts';
	import SettingGroup from '../components/settings/SettingGroup.svelte';
	import SettingRow from '../components/settings/SettingRow.svelte';
	import NodChannel from './NodChannel.svelte';

	type Info = { available?: boolean };
	let shown = $state(false);
	$effect(() => {
		// GET /nod answers administrators only; others see nothing here.
		api.get<Info>('/nod').then(
			(v) => (shown = !!v?.available),
			() => (shown = false),
		);
	});
</script>

{#if shown}
	<SettingGroup id="nod" title="Nod" desc={t('nod198.channel.appCenterHint')}>
		<div class="pad" data-nod-app-center><NodChannel /></div>
		<SettingRow icon="users" title={t('nod198.channel.users')} href="/users" />
	</SettingGroup>
{/if}

<style>
	.pad {
		padding: var(--space-2) var(--space-3);
	}
</style>
