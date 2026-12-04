<script lang="ts">
	// 1.83 (AP E-a, E.2): "Selbstständige Läufe" – what the Agent may do in
	// runs nobody watches (tasks, NAS messages, continuations): one level
	// per risk class, one after foreign content, how long approvals wait and
	// how many may be open. Interactive chats keep the rights above.
	import Icon from '#lib/components/Icon.svelte';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
	import {
		levels,
		MAIL_SENDS_DEFAULT,
		RISK_CLASSES,
		type Capability,
		type Level,
		type RiskClass,
		type Settings,
	} from './api.ts';
	import { msg } from './labels.ts';
	import {
		APPROVAL_DAYS,
		MAX_PENDING_ACCOUNT,
		MAX_PENDING_RUN,
		resolveUnattended,
		unattendedPatch,
		type UnattendedView,
	} from './unattended.ts';
	let {
		settings,
		caps,
		pending,
		onsave,
	}: {
		settings: Settings;
		caps: Capability[];
		pending: boolean;
		onsave: (s: Partial<Settings>) => Promise<void>;
	} = $props();
	let draft = $state<UnattendedView>(resolveUnattended(undefined)),
		error = $state(''),
		saved = $state(false),
		dirty = $state(false),
		mailSends = $state(MAIL_SENDS_DEFAULT);
	// The form follows the account until the person changes something.
	$effect.pre(() => {
		const v = resolveUnattended(settings.unattended);
		const sends = settings.limits?.mailSends || MAIL_SENDS_DEFAULT;
		if (!dirty) {
			draft = v;
			mailSends = sends;
		}
	});
	const changeFree = $derived(caps.find((c) => c.id === 'change.free')?.effective ?? 'ask');
	const u = (key: string) => msg('unattended.' + key);
	function edit() {
		dirty = true;
		saved = false;
	}
	function setLevel(column: 'classes' | 'foreign', c: RiskClass, l: Level) {
		draft = { ...draft, [column]: { ...draft[column], [c]: l } };
		edit();
	}
	async function save() {
		error = '';
		saved = false;
		try {
			await onsave({
				unattended: unattendedPatch(draft, settings.unattended?.quietHours),
				// 1.83 (AP F.5): the day limit of mails to send (AP K adds its own).
				limits: { mailSends },
			});
			dirty = false;
			saved = true;
		} catch (e) {
			error = apiErrorText(e);
		}
	}
	const icons: Record<RiskClass, 'eye' | 'check' | 'edit' | 'warning'> = {
		read: 'eye',
		own_low: 'check',
		own_change: 'edit',
		critical: 'warning',
	};
</script>

<section class="pa-unattended" aria-labelledby="pa-unattended-title">
	<h3 id="pa-unattended-title"><Icon name="clock" />{u('title')}</h3>
	<p class="pa-muted">{u('note')}</p>
	{#if !draft.saved}<p class="pa-status" role="status">
			<Icon name="info" size={14} />{t('pa.unattended.notSaved' as MessageKey, {
				level: msg(changeFree),
			})}
		</p>{/if}
	<label class="pa-toggle"
		><input
			type="checkbox"
			checked={draft.enabled}
			disabled={pending}
			onchange={(e) => {
				draft = { ...draft, enabled: e.currentTarget.checked };
				edit();
			}}
		/>{u('enabled')}</label
	>
	{#if !draft.enabled}<p class="pa-status" role="status">
			<Icon name="pause" size={14} />{u('offHint')}
		</p>{/if}
	<ul class="pa-unattended-classes">
		{#each RISK_CLASSES as c (c)}<li>
				<p class="pa-unattended-head"><Icon name={icons[c]} /><b>{u('class.' + c)}</b></p>
				<p class="pa-unattended-text">{u('class.' + c + '.text')}</p>
				<div class="pa-unattended-levels">
					<label class="pa-field"
						>{u('inRun')}<select
							value={draft.classes[c]}
							disabled={pending || !draft.enabled}
							onchange={(e) => setLevel('classes', c, e.currentTarget.value as Level)}
							>{#each levels as v (v)}<option value={v}>{msg(v)}</option>{/each}</select
						></label
					>
					<label class="pa-field"
						>{u('afterForeign')}<select
							value={draft.foreign[c]}
							disabled={pending || !draft.enabled}
							onchange={(e) => setLevel('foreign', c, e.currentTarget.value as Level)}
							>{#each levels as v (v)}<option value={v}>{msg(v)}</option>{/each}</select
						></label
					>
				</div>
			</li>{/each}
	</ul>
	<p class="pa-muted">{u('originCheck')}</p>
	<p class="pa-muted">{u('hard')}</p>
	<div class="pa-unattended-numbers">
		<label class="pa-field"
			>{u('approvalDays')}<input
				class="field"
				type="number"
				min={APPROVAL_DAYS.min}
				max={APPROVAL_DAYS.max}
				required
				value={draft.approvalDays}
				disabled={pending || !draft.enabled}
				oninput={(e) => {
					draft = { ...draft, approvalDays: Number(e.currentTarget.value) };
					edit();
				}}
			/></label
		>
		<label class="pa-field"
			>{u('maxPending')}<input
				class="field"
				type="number"
				min={MAX_PENDING_RUN.min}
				max={MAX_PENDING_RUN.max}
				required
				value={draft.maxPending}
				disabled={pending || !draft.enabled}
				oninput={(e) => {
					draft = { ...draft, maxPending: Number(e.currentTarget.value) };
					edit();
				}}
			/></label
		>
		<label class="pa-field"
			>{u('maxPendingAccount')}<input
				class="field"
				type="number"
				min={MAX_PENDING_ACCOUNT.min}
				max={MAX_PENDING_ACCOUNT.max}
				required
				value={draft.maxPendingAccount}
				disabled={pending || !draft.enabled}
				oninput={(e) => {
					draft = { ...draft, maxPendingAccount: Number(e.currentTarget.value) };
					edit();
				}}
			/></label
		>
		<label class="pa-field"
			>{u('mailSends')}<input
				class="field"
				type="number"
				min="1"
				max="100"
				required
				value={mailSends}
				disabled={pending}
				oninput={(e) => {
					mailSends = Number(e.currentTarget.value);
					edit();
				}}
			/><small>{u('mailSendsHint')}</small></label
		>
	</div>
	<label class="pa-toggle"
		><input
			type="checkbox"
			checked={draft.resumeAuto}
			disabled={pending || !draft.enabled}
			onchange={(e) => {
				draft = { ...draft, resumeAuto: e.currentTarget.checked };
				edit();
			}}
		/>{u('resumeAuto')}</label
	>
	<div class="pa-unattended-save">
		<button class="pa-button" disabled={pending} onclick={() => void save()}>{msg('save')}</button
		>{#if saved}<small role="status"><Icon name="check" size={14} />{msg('saved')}</small>{/if}
	</div>
	{#if error}<p class="pa-warning" role="alert">{error}</p>{/if}
</section>

<style>
	.pa-unattended {
		display: grid;
		gap: 10px;
		margin-top: 16px;
	}
	.pa-unattended h3 {
		display: flex;
		align-items: center;
		gap: 6px;
		margin: 0;
	}
	.pa-unattended > .pa-muted,
	.pa-unattended > .pa-status {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.pa-unattended-classes {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 8px;
	}
	.pa-unattended-classes li {
		display: grid;
		gap: 6px;
		padding: 10px 12px;
		border-radius: 12px;
		background: color-mix(in srgb, var(--pa-text) 6%, transparent);
	}
	.pa-unattended-head {
		display: flex;
		align-items: center;
		gap: 6px;
		margin: 0;
	}
	.pa-unattended-text {
		margin: 0;
		font-size: 0.92em;
		overflow-wrap: anywhere;
		white-space: normal;
	}
	.pa-unattended-levels,
	.pa-unattended-numbers {
		display: flex;
		flex-wrap: wrap;
		gap: 8px 16px;
	}
	.pa-unattended-levels .pa-field,
	.pa-unattended-numbers .pa-field {
		flex: 1 1 12em;
		min-width: 0;
	}
	.pa-unattended-save {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
	}
	.pa-unattended-save small {
		display: inline-flex;
		align-items: center;
		gap: 4px;
	}
</style>
