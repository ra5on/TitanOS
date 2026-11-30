<script lang="ts">
	// 1.56 (PLAN §140): Notizen – a program in its window, on the phone and,
	// started from the home screen (/notizen?app=1), a web app of its own.
	import { page } from '$app/state';
	import { notesAppMode } from '#lib/notes-app.ts';
	import NotesApp from '#lib/notes/NotesApp.svelte';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { pagePath, pageTitle } from '#lib/page-title.svelte.ts';

	const standalone = $derived(notesAppMode(page.url));
	$effect(() => {
		const shown = t('notes.title');
		pagePath.value = [];
		pageTitle.value = shown;
		return () => {
			if (pageTitle.value === shown) pageTitle.value = '';
		};
	});
</script>

<NotesApp {standalone} />
