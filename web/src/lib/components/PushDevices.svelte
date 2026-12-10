<script lang="ts">
	// Notifications on this device (Web Push): switch on here, then this
	// browser or the app on the home screen shows what the bell shows, from
	// the level set under "send from". iPhones only from the home screen.
	import { kyceVisible } from '#lib/kyce/visible.ts';
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { formatDate, formatDateTime } from '#lib/format.ts';
	import Dialog from './Dialog.svelte';
	import SettingGroup from './settings/SettingGroup.svelte';
	import {
		appleMobile,
		currentSubscription,
		deviceName,
		pushSupported,
		PUSH_GROUPS,
		standalone,
		subscribe,
		type PushDevice,
	} from '#lib/web-push.ts';

	/** For an account with the role "Benutzer": only its agent's messages (PLAN 58). */
	// `bare`: inside a row of the control panel (PLAN 78-1) – the row carries
	// the name and the explanation, so no heading here; without it the
	// component brings its own plain heading (the agent's settings).
	let { personal = false, bare = false }: { personal?: boolean; bare?: boolean } = $props();
	let devices = $state<PushDevice[] | null>(null);
	async function setKinds(
		device: PushDevice,
		kind: 'nas' | 'agent' | 'camera' | 'mail' | 'priorityOnly',
		on: boolean,
	) {
		const off = new Set(device.off ?? []);
		if (kind !== 'priorityOnly') {
			if (on) off.delete(kind);
			else off.add(kind);
		}
		error = '';
		try {
			const next = await api.put<PushDevice>(`/notifications/push/${device.id}`, {
				nas: !off.has('nas'),
				...(kind === 'priorityOnly' ? { priorityOnly: on } : {}),
				agent: !off.has('agent'),
				camera: !off.has('camera'),
				// 1.05: new mail in T-Mail; only sent where T-Mail is released.
				...(session.services?.mail ? { mail: !off.has('mail') } : {}),
			});
			devices = (devices ?? []).map((d) => (d.id === next.id ? next : d));
		} catch (err) {
			error = apiErrorText(err);
		}
	}
	// 1.79 (owner 03.12.2026): single groups of TitanOS messages.
	async function setGroup(device: PushDevice, group: string, on: boolean) {
		error = '';
		try {
			const next = await api.put<PushDevice>(`/notifications/push/${device.id}`, {
				nas: !device.off?.includes('nas'),
				agent: !device.off?.includes('agent'),
				groups: { [group]: on },
			});
			devices = (devices ?? []).map((d) => (d.id === next.id ? next : d));
		} catch (err) {
			error = apiErrorText(err);
		}
	}
	let publicKey = $state('');
	let thisDevice = $state('');
	let openedTest = $state('');
	let busy = $state(false);
	let message = $state('');
	let error = $state('');
	let removing = $state<PushDevice | null>(null);
	let supported = $state(true);
	let needsHomeScreen = $state(false);
	let denied = $state(false);

	function fail(err: unknown) {
		error = err instanceof Error && err.message === 'denied' ? t('push.denied') : apiErrorText(err);
	}

	async function readOpened() {
		try {
			const cache = await caches.open('titanos-push-test');
			const receipt = await (await cache.match('/__push/opened'))?.json();
			openedTest =
				receipt?.device === thisDevice && receipt?.user === session.data?.user?.name
					? formatDateTime(new Date(receipt.opened))
					: '';
		} catch {
			openedTest = '';
		}
	}

	async function load() {
		try {
			const answer = await api.get<{ publicKey: string; devices: PushDevice[] }>(
				'/notifications/push',
			);
			publicKey = answer.publicKey;
			devices = answer.devices;
			const subscription = await currentSubscription().catch(() => null);
			const id = subscription ? await idOf(subscription) : '';
			thisDevice = devices.some((d) => d.id === id) ? id : '';
			if (thisDevice) await readOpened();
		} catch (err) {
			fail(err);
		}
	}

	// The NAS names a device by a hash of its endpoint (first 8 bytes of SHA-256).
	async function idOf(subscription: PushSubscription): Promise<string> {
		const digest = await crypto.subtle.digest(
			'SHA-256',
			new TextEncoder().encode(subscription.endpoint),
		);
		return [...new Uint8Array(digest).slice(0, 8)]
			.map((b) => b.toString(16).padStart(2, '0'))
			.join('');
	}

	onMount(() => {
		supported = pushSupported();
		needsHomeScreen = appleMobile(navigator.userAgent, navigator.maxTouchPoints) && !standalone();
		denied = supported && Notification.permission === 'denied';
		void load();
		const receive = (e: MessageEvent) => {
			if (e.data?.type === 'open' && thisDevice) void readOpened();
		};
		navigator.serviceWorker?.addEventListener('message', receive);
		return () => navigator.serviceWorker?.removeEventListener('message', receive);
	});

	async function enable() {
		busy = true;
		error = message = '';
		try {
			const device = await subscribe(
				publicKey,
				deviceName(navigator.userAgent, navigator.maxTouchPoints),
			);
			thisDevice = device.id;
			await load();
			message = t('push.enabled');
		} catch (err) {
			fail(err);
			denied = Notification.permission === 'denied';
		} finally {
			busy = false;
		}
	}

	async function test(device: PushDevice) {
		busy = true;
		error = message = '';
		try {
			await api.post(`/notifications/push/${device.id}/test`, {});
			message = t('push.testSent', { name: device.name });
		} catch (err) {
			fail(err);
			await load();
		} finally {
			busy = false;
		}
	}

	async function remove(device: PushDevice) {
		busy = true;
		error = message = '';
		try {
			await api.delete(`/notifications/push/${device.id}`);
			if (device.id === thisDevice) {
				const subscription = await currentSubscription().catch(() => null);
				await subscription?.unsubscribe();
				thisDevice = '';
			}
			removing = null;
			await load();
		} catch (err) {
			fail(err);
		} finally {
			busy = false;
		}
	}
</script>

{#snippet body()}
	{#if !supported && !needsHomeScreen}
		<p class="notice-warn">{t(window.isSecureContext ? 'push.unsupported' : 'push.needsHttps')}</p>
	{:else if needsHomeScreen}
		<p class="notice-warn">{t('push.homeScreen')}</p>
	{:else if denied}
		<p class="notice-warn">{t('push.blocked')}</p>
	{:else if !thisDevice}
		<div class="row-actions">
			<button type="button" class="btn btn-primary" disabled={busy || !publicKey} onclick={enable}
				>{t('push.enable')}</button
			>
		</div>
	{/if}
	{#if message}<p class="muted" role="status">{message}</p>{/if}
	{#if error}<p class="notice-error" role="alert">{error}</p>{/if}
	{#if devices?.length}
		<ul class="devices divided">
			{#each devices as device (device.id)}
				<li>
					<span class="name"
						>{device.name || device.service}<span class="chip"
							>{t(device.app === 'agent' ? 'push.appAgent' : 'push.appTitanOS')}</span
						>{#if device.id === thisDevice}<span class="chip ok">{t('push.thisDevice')}</span
							>{/if}</span
					>
					<span class="muted small"
						>{t('push.since', { date: formatDate(new Date(device.created)) })}</span
					>
					{#if device.id === thisDevice && openedTest}<span class="muted small"
							>{t('push.testOpened', { time: openedTest })}</span
						>{/if}
					<span class="kinds">
						<label class="check"
							><input
								type="checkbox"
								checked={!!device.priorityOnly}
								disabled={busy}
								onchange={(e) => setKinds(device, 'priorityOnly', e.currentTarget.checked)}
							/><span>{t('push.priorityOnly')}</span></label
						>
						{#if !personal}<label class="check"
								><input
									type="checkbox"
									checked={!device.off?.includes('nas')}
									disabled={busy}
									onchange={(e) => setKinds(device, 'nas', e.currentTarget.checked)}
								/><span>{t('push.kindNas')}</span></label
							>{/if}
						{#if !personal && !device.off?.includes('nas')}
							<!-- 1.79: which TitanOS messages, by group. -->
							<fieldset class="groups">
								<legend class="muted small">{t('push.groups')}</legend>
								{#each PUSH_GROUPS as group (group)}<label class="check"
										><input
											type="checkbox"
											checked={!device.offGroups?.includes(group)}
											disabled={busy}
											onchange={(e) => setGroup(device, group, e.currentTarget.checked)}
										/><span>{t(`push.group.${group}`)}</span></label
									>{/each}
							</fieldset>
						{/if}
						{#if kyceVisible}<label class="check"
								><input
									type="checkbox"
									checked={!device.off?.includes('agent')}
									disabled={busy}
									onchange={(e) => setKinds(device, 'agent', e.currentTarget.checked)}
								/><span>{t('push.kindAgent')}</span></label
							>{/if}
						<!-- PLAN 82-3: messages of cameras that name this account. -->
						<label class="check"
							><input
								type="checkbox"
								checked={!device.off?.includes('camera')}
								disabled={busy}
								onchange={(e) => setKinds(device, 'camera', e.currentTarget.checked)}
							/><span>{t('push.kindCamera')}</span></label
						>
						{#if session.services?.mail}
							<!-- 1.05: new mail in the account's own mailboxes (T-Mail). -->
							<label class="check"
								><input
									type="checkbox"
									checked={!device.off?.includes('mail')}
									disabled={busy}
									onchange={(e) => setKinds(device, 'mail', e.currentTarget.checked)}
								/><span>{t('push.kindMail')}</span></label
							>
						{/if}
					</span>
					<span class="row-actions">
						<button type="button" class="btn small" disabled={busy} onclick={() => test(device)}
							>{t('push.test')}</button
						>
						<button
							type="button"
							class="btn small"
							disabled={busy}
							onclick={() => (removing = device)}>{t('push.remove')}</button
						>
					</span>
				</li>
			{/each}
		</ul>
	{:else if devices}
		<p class="muted">{t('push.none')}</p>
	{/if}
{/snippet}

{#if bare}
	<div class="bare">{@render body()}</div>
{:else}
	<!-- PLAN 78-5 (the agent's settings): a plain heading, the devices in one row. -->
	<SettingGroup
		title={t('push.title')}
		id="push"
		desc={personal ? t('push.introPersonal') : t('push.intro')}
	>
		<div class="srow plain">
			<div class="srow-block bare">{@render body()}</div>
		</div>
	</SettingGroup>
{/if}

{#if removing}
	<Dialog title={t('push.remove')} onclose={() => (removing = null)}>
		<p>{t('push.removeText', { name: removing.name || removing.service })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (removing = null)}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn btn-danger"
				disabled={busy}
				onclick={() => removing && remove(removing)}>{t('push.remove')}</button
			>
		</div>
	</Dialog>
{/if}

<style>
	.bare {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		min-width: 0;
	}
	.bare :global(p) {
		margin: 0;
	}
	.devices {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.devices li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1-5) var(--space-3);
		padding: var(--space-2) 0;
	}
	.name {
		display: inline-flex;
		gap: var(--space-2);
		align-items: center;
		font-weight: 500;
	}
	.devices .row-actions {
		margin-left: auto;
	}
	.groups {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		flex-basis: 100%;
		margin: 0;
		padding: var(--space-1) 0 var(--space-1) var(--space-4);
		border: 0;
		border-left: 2px solid var(--border);
	}
	.groups legend {
		padding: 0;
		margin-bottom: var(--space-1);
		flex-basis: 100%;
	}
	.kinds {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-4);
	}
</style>
