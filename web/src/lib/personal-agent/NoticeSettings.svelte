<script lang="ts">
	// 1.83 (AP J): Einstellungen › Mitteilungen of the Agent. Push only (Web
	// Push) and the bell, also while the Agent is open (owner 03.12.2026);
	// which messages, whether a push may show content, quiet hours, the
	// daily limit of the Agent's own messages and what became of the last
	// deliveries (GET …/notify-state, RAM of titand).
	import { onMount } from 'svelte';
	import Icon, { type IconName } from '#lib/components/Icon.svelte';
	import PushDevices from '#lib/components/PushDevices.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import {
		notifyState,
		type Delivery,
		type NoticePrefs,
		type NotifyState,
		type Settings,
	} from './api.ts';
	import { msg } from './labels.ts';

	let {
		settings,
		pending,
		onsave,
		deliveryState: initial,
	}: {
		settings: Settings;
		pending: boolean;
		onsave: (s: Partial<Settings>) => Promise<void>;
		/** Tests hand the delivery state in; otherwise it is read on mount. */
		deliveryState?: NotifyState;
	} = $props();
	const DAILY = 20;
	let delivery = $state<NotifyState | undefined>(undefined),
		error = $state(''),
		from = $state(''),
		to = $state(''),
		daily = $state(DAILY),
		// The fields follow the account (every poll) until the person types.
		quietDirty = $state(false),
		dailyDirty = $state(false);
	const prefs = $derived<Required<NoticePrefs>>({
		result: settings.notifications?.result ?? true,
		blocker: settings.notifications?.blocker ?? true,
		approval: settings.notifications?.approval ?? true,
		reminder: settings.notifications?.reminder ?? true,
		alarm: settings.notifications?.alarm ?? true,
		showContent: settings.notifications?.showContent ?? false,
		daily: settings.notifications?.daily || DAILY,
	});
	$effect.pre(() => {
		const q = settings.unattended?.quietHours;
		const d = prefs.daily;
		if (!quietDirty) {
			from = q?.from ?? '';
			to = q?.to ?? '';
		}
		if (!dailyDirty) daily = d;
	});
	const switches = ['reminder', 'alarm', 'approval', 'blocker', 'result'] as const;
	onMount(() => {
		if (initial) {
			delivery = initial;
			return;
		}
		notifyState()
			.then((s) => (delivery = s))
			.catch(() => {});
	});
	async function save(patch: Partial<NoticePrefs>) {
		error = '';
		try {
			await onsave({ notifications: { ...prefs, ...patch } });
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	async function saveQuiet(clear = false) {
		error = '';
		try {
			await onsave({
				unattended: { quietHours: clear ? { from: '', to: '' } : { from, to } },
			});
			quietDirty = false;
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	// The last push that went (or should have gone) to a device.
	const last = $derived(
		delivery?.deliveries.find((d) => d.status !== 'quiet' && d.status !== 'bell'),
	);
	const failed = $derived(
		!!last && ['failed', 'gone', 'no_devices', 'partial'].includes(last.status),
	);
	const statusIcon: Record<Delivery['status'], IconName> = {
		pending: 'clock',
		sent: 'check',
		partial: 'warning',
		failed: 'warning',
		gone: 'warning',
		no_devices: 'warning',
		quiet: 'moon',
		bell: 'bell',
	};
	function when(at: string): string {
		return new Date(at).toLocaleString(undefined, {
			day: '2-digit',
			month: '2-digit',
			hour: '2-digit',
			minute: '2-digit',
		});
	}
</script>

<p class="pa-status" role="note"><Icon name="info" size={14} />{msg('notice.openTab')}</p>
{#each switches as v (v)}<label class="pa-toggle"
		><input
			type="checkbox"
			checked={prefs[v]}
			disabled={pending}
			onchange={(e) => void save({ [v]: e.currentTarget.checked })}
		/>{msg('notice.' + v)}</label
	>{/each}
<p class="pa-muted">{msg('notice.always')}</p>
<label class="pa-toggle"
	><input
		type="checkbox"
		checked={prefs.showContent}
		disabled={pending}
		onchange={(e) => void save({ showContent: e.currentTarget.checked })}
	/>{msg('notice.showContent')}</label
>
<p class="pa-muted">{msg('notice.showContentNote')}</p>

<h3><Icon name="moon" />{msg('notice.quiet')}</h3>
<p class="pa-muted">{msg('notice.quietNote')}</p>
<form
	class="pa-notice-quiet"
	onsubmit={(e) => {
		e.preventDefault();
		void saveQuiet();
	}}
>
	<label class="pa-field"
		>{msg('notice.quietFrom')}<input
			class="field"
			type="time"
			required
			bind:value={from}
			oninput={() => (quietDirty = true)}
		/></label
	>
	<label class="pa-field"
		>{msg('notice.quietTo')}<input
			class="field"
			type="time"
			required
			bind:value={to}
			oninput={() => (quietDirty = true)}
		/></label
	>
	<button class="pa-link" type="submit" disabled={pending || !from || !to || from === to}
		>{msg('notice.quietSave')}</button
	>
	{#if settings.unattended?.quietHours}<button
			class="pa-link"
			type="button"
			disabled={pending}
			onclick={() => void saveQuiet(true)}>{msg('notice.quietClear')}</button
		>{/if}
</form>

<label class="pa-field"
	>{msg('notice.daily')}<input
		class="field"
		type="number"
		min="1"
		max="100"
		bind:value={daily}
		disabled={pending}
		oninput={() => (dailyDirty = true)}
		onchange={async () => {
			const n = Math.round(Number(daily));
			if (n >= 1 && n <= 100 && n !== prefs.daily) await save({ daily: n });
			dailyDirty = false;
		}}
	/></label
>
{#if delivery}<small class="pa-muted"
		>{t('pa.notice.dailyUsed' as MessageKey, {
			used: delivery.notifyMe.used,
			limit: delivery.notifyMe.limit,
		})}</small
	>{/if}

<h3><Icon name="bell" />{msg('notice.delivery')}</h3>
{#if !delivery}<p class="pa-muted">{msg('notice.deliveryNone')}</p>
{:else}
	{#if failed && last}<p class="pa-warning" role="status">
			<Icon name="warning" size={14} />{msg('notice.lastFailed')} · {msg(
				'notice.status.' + last.status,
			)}{last.error ? ' · ' + last.error : ''}
		</p>{:else if last}<p class="pa-status" role="status">
			<Icon name="check" size={14} />{msg('notice.lastOk')} · {when(last.at)}
		</p>{/if}
	{#if delivery.devices === 0}<p class="pa-status">
			<Icon name="info" size={14} />{msg('notice.noDevices')}
		</p>{/if}
	{#if delivery.deliveries.length}<ul class="pa-notice-log">
			{#each delivery.deliveries.slice(0, 5) as d (d.id)}<li>
					<Icon name={statusIcon[d.status] ?? 'bell'} size={14} /><span
						><b>{msg('notice.kind.' + d.kind)}</b> · {msg('notice.status.' + d.status)}<small
							>{when(d.at)}</small
						></span
					>
				</li>{/each}
		</ul>{:else}<p class="pa-muted">{msg('notice.deliveryNone')}</p>{/if}
{/if}
{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
<!-- 1.39: notifications on this device from inside the Agent – iOS asks
     only from a tap in the app on the home screen. -->
<div class="pa-push"><PushDevices personal bare /></div>
