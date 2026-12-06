<script lang="ts">
	// 1.88: where Kyce keeps chats, messenger conversations and knowledge
	// (the folder of the Agent). Only administrators may move it; titand
	// moves it once and keeps it on one volume.
	import { api, ApiError } from '#lib/api.ts';
	import { apiErrorText } from '#lib/i18n/index.svelte.ts';
	import { formatBytes } from '#lib/format.ts';

	type Volume = { name: string; kind?: string; sizeBytes: number; freeBytes: number };
	type Place = {
		volumes: Volume[];
		chosen: string;
		current: string;
		default: string;
		moving: boolean;
	};
	let { tr }: { tr: (de: string, en: string) => string } = $props();
	let place = $state<Place>(),
		error = $state(''),
		saving = $state(false);
	async function load() {
		try {
			place = await api.get<Place>('/kyce/storage');
			error = '';
			if (place.moving) setTimeout(load, 2000);
		} catch (e) {
			error =
				e instanceof ApiError && e.status === 403
					? tr(
							'Den Speicherort legt ein Administrator fest.',
							'An administrator chooses the storage location.',
						)
					: apiErrorText(e);
		}
	}
	void load();
	async function choose(volume: string) {
		if (saving) return;
		saving = true;
		try {
			place = await api.put<Place>('/kyce/storage', { volume });
			error = '';
			if (place.moving) setTimeout(load, 1500);
		} catch (e) {
			error = apiErrorText(e);
		} finally {
			saving = false;
		}
	}
	const kind = (k?: string) =>
		k === 'ssd'
			? 'SSD/NVMe'
			: k === 'hdd'
				? tr('Festplatte (HDD)', 'Hard disk (HDD)')
				: k === 'usb'
					? 'USB'
					: k === 'mixed'
						? tr('SSD und HDD gemischt', 'Mixed SSD and HDD')
						: '';
</script>

<h3>{tr('Speicherort von Kyce', 'Kyce storage')}</h3>
<p>
	{tr(
		'Chats, Messenger-Unterhaltungen (verschlüsselt), Wissen und Aufträge liegen im Ordner des Agenten. Eine SSD/NVMe ist schneller und weckt keine schlafenden Festplatten.',
		'Chats, messenger conversations (encrypted), knowledge and jobs live in the Agent’s folder. An SSD/NVMe is faster and does not wake sleeping disks.',
	)}
</p>
{#if error}<p role="alert">{error}</p>{/if}
{#if place}
	<p>
		{tr('Jetzt auf', 'Now on')}: <b>{place.current || place.default || '–'}</b>
		{#if place.moving}· {tr('wird umgezogen …', 'moving …')}{/if}
	</p>
	<div class="choices" role="radiogroup" aria-label={tr('Speicherort', 'Storage')}>
		<label>
			<input
				type="radio"
				name="kyce-storage"
				checked={!place.chosen}
				disabled={saving || place.moving}
				onchange={() => choose('')}
			/>
			<span
				>{tr('Automatisch wie die Systemdaten', 'Automatic, like the system data')}
				{#if place.default}({place.default}){/if}</span
			>
		</label>
		{#each place.volumes as v}
			<label>
				<input
					type="radio"
					name="kyce-storage"
					checked={place.chosen === v.name}
					disabled={saving || place.moving}
					onchange={() => choose(v.name)}
				/>
				<span>
					<b>{v.name}</b>
					{#if kind(v.kind)}· {kind(v.kind)}{/if}
					{#if v.kind === 'ssd'}· {tr('empfohlen', 'recommended')}{/if}
					· {formatBytes(v.freeBytes)}
					{tr('frei', 'free')}
				</span>
			</label>
		{/each}
	</div>
	<p class="hint">
		{tr(
			'Beim Wechsel kopiert TitanOS alles, prüft es und löscht erst danach die alten Dateien. Kyce pausiert dafür kurz.',
			'When you switch, TitanOS copies everything, checks it and only then removes the old files. Kyce pauses briefly.',
		)}
	</p>
{/if}

<style>
	.choices {
		display: flex;
		flex-direction: column;
		gap: 0.35rem;
		margin: 0.5rem 0;
	}
	label {
		display: flex;
		gap: 0.5rem;
		align-items: flex-start;
		overflow-wrap: anywhere;
	}
	.hint {
		opacity: 0.85;
		font-size: 0.85rem;
	}
</style>
