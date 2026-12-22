<script lang="ts">
	import { t, apiErrorText } from '../i18n/index.svelte.ts';
	import { onMount, untrack } from 'svelte';
	import PhoneContact from './PhoneContact.svelte';
	let { initialText = '' }: { initialText?: string } = $props();
	import { api, ApiError } from '../api.ts';
	import ReconfirmFields, { reconfirmComplete } from '../components/ReconfirmFields.svelte';
	type Draft = { id: string; number: string; text: string; revision: number; opened: boolean };
	type Phone = { id: string; name: string; paired: boolean; seen: number; drafts: Draft[] | null };
	type Reply = { devices?: Phone[]; device?: Phone; code?: string };
	let devices = $state<Phone[]>([]),
		target = $state(''),
		name = $state(''),
		password = $state(''),
		otp = $state(''),
		code = $state(''),
		number = $state(''),
		body = $state(untrack(() => initialText)),
		id = $state(''),
		rev = $state(0),
		error = $state(''),
		busy = $state(false);
	let requestId = '';
	let phone = $derived(devices.find((p) => p.id === target));
	const call = (op: string, data: Record<string, unknown> = {}) =>
		api.post<Reply>('/kyce/phones', { op, ...data });
	async function refresh() {
		devices = (await call('list')).devices ?? [];
	}
	async function action(fn: () => Promise<void>) {
		if (busy) return;
		busy = true;
		error = '';
		try {
			await fn();
			await refresh();
		} catch (e) {
			error =
				e instanceof ApiError
					? apiErrorText(e)
					: e instanceof Error
						? e.message
						: t('phone.kyce.unreachable');
		} finally {
			busy = false;
		}
	}
	function pair(event: SubmitEvent) {
		event.preventDefault();
		void action(async () => {
			if (location.protocol !== 'https:') throw Error(t('phone.kyce.https'));
			let r: Reply;
			try {
				r = await call('pair', { name, password, code: otp.trim() });
			} catch (e) {
				if (e instanceof ApiError && e.code === 'invalid_code') otp = '';
				throw e;
			}
			name = password = otp = '';
			code = location.origin + '#' + r.code;
			target = r.device!.id;
			reset();
			body = initialText;
		});
	}
	function reset() {
		requestId = '';
		id = '';
		rev = 0;
		number = '';
		body = '';
	}
	onMount(() => {
		void action(async () => {});
	});
</script>

<section class="phones">
	<h2>{t('phone.kyce.title')}</h2>
	<form onsubmit={pair}>
		<label
			>{t('phone.kyce.name')}
			<input
				class="field"
				bind:value={name}
				maxlength="60"
				placeholder={t('phone.kyce.example')}
			/></label
		>
		{#if name.trim()}<ReconfirmFields bind:password bind:code={otp} />{/if}
		<button class="btn" disabled={busy || !name.trim() || !reconfirmComplete(password, otp)}
			>{t('phone.kyce.pair')}</button
		>
	</form>
	{#if code}<p>{t('phone.kyce.instructions')}</p>
		<input class="field" aria-label={t('phone.kyce.link')} readonly value={code} /><button
			type="button"
			class="btn"
			onclick={() => {
				code = '';
			}}>{t('phone.kyce.hide')}</button
		>{/if}
	<label
		>{t('phone.kyce.device')}
		<select
			class="field"
			bind:value={target}
			disabled={busy}
			onchange={() => {
				code = '';
				reset();
				body = initialText;
			}}
			><option value="">{t('phone.kyce.select')}</option>{#each devices as p (p.id)}<option
					value={p.id}>{p.name}</option
				>{/each}</select
		></label
	>
	<button type="button" class="btn" disabled={busy} onclick={() => action(async () => {})}
		>{t('phone.kyce.refresh')}</button
	>
	{#if phone}<p>
			{phone.paired
				? t('phone.kyce.seen') + new Date(phone.seen * 1000).toLocaleString()
				: t('phone.kyce.pending')}
		</p>
		<button
			type="button"
			class="btn"
			disabled={busy}
			onclick={() =>
				action(async () => {
					if (!window.confirm(t('phone.kyce.removeConfirm'))) return;
					await call('revoke', { device: target });
					target = '';
					code = '';
					reset();
				})}>{t('phone.kyce.unpair')}</button
		>
		{#if phone.paired}<h3>{t('phone.kyce.draft')}</h3>
			{#key target}<PhoneContact
					onpick={(value) => {
						number = value;
					}}
				/>{/key}
			<label
				>{t('phone.kyce.number')}
				<input class="field" bind:value={number} placeholder="+49…" /></label
			><label
				>{t('phone.kyce.text')}
				<textarea class="field" bind:value={body} maxlength="4096"></textarea></label
			>
			<button
				type="button"
				class="btn"
				disabled={busy || !body.trim() || !number}
				onclick={() =>
					action(async () => {
						if (!id && !requestId) requestId = crypto.randomUUID().replaceAll('-', '');
						await call('save', {
							device: target,
							id,
							requestId,
							revision: rev,
							number,
							text: body,
						});
						reset();
					})}>{id ? t('phone.kyce.save') : t('phone.kyce.continue')}</button
			>
			{#each phone.drafts ?? [] as d (d.id)}<article>
					<strong>{d.number}</strong>
					<p>{d.text}</p>
					<small>{d.opened ? t('phone.kyce.opened') : t('phone.kyce.queued')}</small>
					{#if !d.opened}<button
							type="button"
							class="btn"
							onclick={() => {
								id = d.id;
								rev = d.revision;
								number = d.number;
								body = d.text;
							}}>{t('phone.kyce.edit')}</button
						>{/if}
					<button
						type="button"
						class="btn"
						disabled={busy}
						onclick={() =>
							action(async () => {
								await call('remove', { device: target, id: d.id, revision: d.revision });
								if (id === d.id) reset();
							})}>{t('phone.kyce.remove')}</button
					>
				</article>{/each}{/if}{/if}
	{#if error}<p role="alert">{error}</p>{/if}
</section>

<style>
	.phones,
	.phones form {
		display: grid;
		gap: 0.65rem;
		max-width: 42rem;
	}
	.phones label,
	.phones article {
		display: grid;
		gap: 0.4rem;
	}
	.phones :is(input, textarea, select) {
		max-width: 100%;
		min-width: 0;
	}
	.phones article p {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.phones button {
		justify-self: start;
	}
</style>
