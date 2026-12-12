<script lang="ts">
	import PhoneHandoff from '#lib/kyce/PhoneHandoff.svelte';
	// Handy und Tablet (owner 28.11.2026): everything to connect a phone or a
	// tablet on one page, in the order a person goes through it – TitanOS as
	// an app on the home screen (on the iPhone needed for notifications),
	// notifications, calendar and contacts on the iPhone, the Android apps,
	// then where the connected devices are listed. Every part is the
	// component of its own page with its own server checks; only the order
	// and the short texts are this page's.
	import { api } from '#lib/api.ts';
	import PageHead from '#lib/components/PageHead.svelte';
	import PushDevices from '#lib/components/PushDevices.svelte';
	import SettingGroup from '#lib/components/settings/SettingGroup.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { describeAddress } from '#lib/pim/address-text.ts';
	import type { DeviceSetup } from '#lib/pim/devices.ts';
	import ProfileSetup from '#lib/pim/ProfileSetup.svelte';
	import { session } from '#lib/session.svelte.ts';
	import AndroidApps from '../../account/AndroidApps.svelte';
	import HomeScreenRow from './HomeScreenRow.svelte';

	// As on "Mein Konto": an account with the role "Benutzer" gets only its
	// own messages (agent, cameras), never those of the NAS.
	const admin = $derived(['owner', 'admin'].includes(session.data?.user?.role ?? ''));
	// T-Kalender and Kontakte are opt-in programs: shown where
	// /services/state says so (appAllowed in desktop/apps.ts).
	const calendar = $derived(session.services?.calendar === true);
	const contacts = $derived(session.services?.contacts === true);
	const pim = $derived(calendar || contacts);
	const iphonePage = $derived(calendar ? '/calendar/iphone' : '/contacts/iphone');

	// What the profile offers (the servers of this NAS), as on the iPhone page.
	let setup = $state<DeviceSetup | null>(null);
	let setupError = $state('');
	let refresh = $state(0);
	$effect(() => {
		if (!pim) return;
		api
			.get<DeviceSetup>('/account/devices/setup')
			.then((r) => {
				setup = { ...r, addresses: r.addresses ?? [] };
				setupError = '';
			})
			.catch((err) => (setupError = apiErrorText(err)));
	});
</script>

<PageHead title={t('phoneSettings.title')}>
	<p class="muted">{t('phoneSettings.intro')}</p>
</PageHead>

<SettingGroup
	title={t('phoneSettings.app.title')}
	desc={t('phoneSettings.app.desc')}
	id="phone-home"
>
	<HomeScreenRow />
</SettingGroup>

<SettingGroup
	title={t('phoneSettings.push.title')}
	desc={t('phoneSettings.push.desc')}
	id="phone-notify"
>
	<SettingRow
		id="phone-push"
		icon="bell"
		title={t('push.title')}
		desc={t(admin ? 'phoneSettings.push.rowDesc' : 'phoneSettings.push.rowDescPersonal')}
		open
	>
		<div class="srow-block"><PushDevices bare personal={!admin} /></div>
	</SettingRow>
	{#if admin}
		<SettingRow
			icon="send"
			title={t('phoneSettings.push.more')}
			desc={t('phoneSettings.push.moreDesc')}
			href="/settings/notifications"
		/>
	{/if}
</SettingGroup>

{#if pim}
	{#if setupError}<p class="notice-error" role="alert">{setupError}</p>{/if}
	<ProfileSetup
		heading={t('phoneSettings.iphone.title')}
		{setup}
		describe={describeAddress}
		{refresh}
		onfetched={() => refresh++}
	/>
	<SettingGroup>
		<SettingRow
			icon="list"
			title={t('phoneSettings.iphone.manual')}
			desc={t('phoneSettings.iphone.manualDesc')}
			href={iphonePage}
		/>
	</SettingGroup>
{/if}

<SettingGroup
	title={t('phoneSettings.android.title')}
	desc={t('phoneSettings.android.desc')}
	id="phone-android"
>
	<AndroidApps />
</SettingGroup>

<SettingGroup
	title={t('phoneSettings.devices.title')}
	desc={t('phoneSettings.devices.desc')}
	id="phone-devices"
>
	<SettingRow
		icon="monitor"
		title={t('account.devices')}
		desc={t('phoneSettings.devices.sessionsDesc')}
		href="/account#acc-devices"
	/>
	{#if pim}
		<SettingRow
			icon="key"
			title={t('phoneSettings.devices.iphone')}
			desc={t('phoneSettings.devices.iphoneDesc')}
			href="{iphonePage}#devices"
		/>
	{/if}
</SettingGroup>
<PhoneHandoff />
