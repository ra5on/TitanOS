<script lang="ts">
	// Handy und Tablet › TitanOS as an app on the home screen: installed,
	// "Installieren" where the browser offers it, otherwise the short way for
	// iOS or the browser menu. Unlike "Mein Konto" (AppInstallCard) without the
	// devices for notifications – they have their own group on this page.
	import Icon from '#lib/components/Icon.svelte';
	import SettingRow from '#lib/components/settings/SettingRow.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { install, isIOS, promptInstall } from '#lib/pwa-install.svelte.ts';

	const ios = isIOS();
</script>

<SettingRow id="phone-app" icon="home" title={t('share.appTitle')}>
	{#snippet description()}
		{#if install.installed}
			{t('phoneSettings.app.installedDesc')}
		{:else if install.prompt}
			{t('phoneSettings.app.promptDesc')}
		{:else}
			{t(ios ? 'share.iosHint' : 'share.otherHint')}
		{/if}
	{/snippet}
	{#snippet control()}
		{#if install.installed}
			<span class="chip ok"><Icon name="check" size={14} />{t('share.installed')}</span>
		{:else if install.prompt}
			<button type="button" class="btn btn-primary" onclick={() => void promptInstall()}
				>{t('share.install')}</button
			>
		{/if}
	{/snippet}
</SettingRow>

<style>
	.chip {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5);
	}
</style>
