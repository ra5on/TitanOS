<script lang="ts">
	import { t } from '../i18n/index.svelte.ts';
	import { searchContacts, loadContact } from '../pim/contacts-api.ts';
	import type { Item, Value } from '../pim/contacts.ts';
	let { onpick }: { onpick: (value: string) => void } = $props();
	let query = $state(''),
		contacts = $state<Item[]>([]),
		phones = $state<Value[]>([]),
		status = $state(''),
		serial = 0;
	function clear() {
		serial++;
		contacts = [];
		phones = [];
		status = '';
	}
	async function search() {
		clear();
		const ticket = serial;
		try {
			const result = await searchContacts(query.trim());
			if (ticket !== serial) return;
			contacts = result.contacts;
			if (!contacts.length) status = t('phone.kyce.notFound');
		} catch {
			if (ticket === serial) status = t('phone.kyce.contactsError');
		}
	}
	async function select(item: Item) {
		phones = [];
		const ticket = ++serial;
		try {
			const c = await loadContact(item.id, item.book);
			if (ticket !== serial) return;
			phones = c.phones;
			status = phones.length ? c.name : t('phone.kyce.noNumber');
		} catch {
			if (ticket === serial) status = t('phone.kyce.sourceError');
		}
	}
</script>

<details>
	<summary>{t('phone.kyce.contacts')}</summary>
	<label>{t('phone.kyce.contactName')} <input bind:value={query} oninput={clear} /></label>
	<button disabled={!query.trim()} onclick={search}>{t('phone.kyce.find')}</button>
	{#each contacts as item (item.book + '/' + item.id)}<button onclick={() => select(item)}
			>{item.name} · {item.book}</button
		>{/each}
	<p aria-live="polite">{status}</p>
	{#each phones as phone}<button onclick={() => onpick(phone.value.replace(/[ ()-]/g, ''))}
			>{phone.value}</button
		>{/each}
</details>
