<script lang="ts">
	// 1.56 (PLAN §140, docs/NOTIZEN.md): the program Notizen – in a window
	// of the desktop, on the phone and as a web app of its own at /notizen.
	// The shared ColumnFrame: folders on the left (own ones as a tree, then
	// what others share), the notes of the place in the middle (pinned
	// first, search on top), the note on the right: Markdown shown with
	// ticking checklists and coloured code, or edited as text and saved by
	// itself a moment after typing. Compact (phone, under 620 px) one level
	// at a time. Every state is said in words, never only by colour; no
	// text is cut, titles wrap between whole words.
	import { onDestroy, onMount, tick } from 'svelte';
	import ColumnFrame, { type FrameLevel } from '#lib/components/ColumnFrame.svelte';
	import { compactView } from '#lib/components/compact.svelte.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { formatBytes, formatDateTime } from '#lib/format.ts';
	import { apiErrorText, t } from '#lib/i18n/index.svelte.ts';
	import { ApiError } from '#lib/api.ts';
	import ShareSheet from '#lib/pim/ShareSheet.svelte';
	import { registerMenuCommands } from '#lib/menu-commands.svelte.ts';
	import {
		attach,
		attachmentURL,
		belowOf,
		createFolder,
		createNote,
		deleteFolder,
		deleteNote,
		depthOf,
		detach,
		folderContent,
		getNote,
		leaveShared,
		loadNotes,
		moveNote,
		pinNote,
		renameFolder,
		saveNote,
		searchNotes,
		toggleLine,
		treeOrder,
		type Folder,
		type Hit,
		type Note,
		type NotesView,
	} from './api.ts';
	import { noteHtml } from './markdown.ts';

	let { standalone = false }: { standalone?: boolean } = $props();

	type Place = { kind: 'all' } | { kind: 'shared' } | { kind: 'folder'; id: string };

	const compact = $derived(compactView());
	let view = $state<NotesView | null>(null);
	let loadError = $state('');
	let place = $state<Place>({ kind: 'all' });
	let level = $state<FrameLevel>('list');
	let selected = $state('');
	let note = $state<Note | null>(null);
	let noteError = $state('');
	let draft = $state('');
	let editing = $state(false);
	let saveState = $state<'saved' | 'saving' | 'dirty' | 'conflict' | 'error'>('saved');
	let saveError = $state('');
	let query = $state('');
	let hits = $state<Hit[] | null>(null);
	let notice = $state('');
	let busy = $state(false);
	let editor = $state<HTMLTextAreaElement | null>(null);
	let fileInput = $state<HTMLInputElement | null>(null);

	// Dialogs.
	let folderDialog = $state<
		{ kind: 'new'; parent: string } | { kind: 'rename'; folder: Folder } | null
	>(null);
	let folderName = $state('');
	let dialogError = $state('');
	let askDelete = $state<Note | null>(null);
	let askFolder = $state<{ folder: Folder; folders: number; notes: number } | null>(null);
	let askLeave = $state<{ id: string; name: string } | null>(null);
	let askDetach = $state<{ id: string; name: string } | null>(null);
	let menuFor = $state('');
	let share = $state<{ kind: 'note' | 'folder'; id: string; name: string } | null>(null);

	const folders = $derived(view?.folders ?? []);
	const own = $derived(treeOrder(folders.filter((f) => !f.sharedBy)));
	const sharedFolders = $derived(treeOrder(folders.filter((f) => !!f.sharedBy)));
	const sharedNotes = $derived((view?.notes ?? []).filter((n) => n.sharedBy && !n.folder));
	const hasShared = $derived(sharedFolders.length > 0 || sharedNotes.length > 0);
	const folderOf = (id?: string) => (id ? folders.find((f) => f.id === id) : undefined);
	const current = $derived(place.kind === 'folder' ? folderOf(place.id) : undefined);

	const listed = $derived.by((): Note[] => {
		const all = view?.notes ?? [];
		if (place.kind === 'shared') return all.filter((n) => n.sharedBy && !n.folder);
		if (place.kind === 'folder') {
			const inside = belowOf(folders, place.id);
			return all.filter((n) => n.folder && inside.has(n.folder));
		}
		return all;
	});
	const pinned = $derived(listed.filter((n) => n.pinned));
	const rest = $derived(listed.filter((n) => !n.pinned));
	const heading = $derived(
		place.kind === 'shared' ? t('notes.side.shared') : current ? current.name : t('notes.side.all'),
	);
	/** Where "Neue Notiz" puts a note: the open folder when the account may write there. */
	const newIn = $derived(current && !current.readOnly ? current.id : '');
	const canNew = $derived(place.kind !== 'shared' && !(current && current.readOnly));

	const titleOf = (n: Pick<Note, 'title'>) => n.title || t('notes.untitled');
	const when = (iso: string) => (iso ? formatDateTime(new Date(iso)) : '');

	async function reload() {
		try {
			view = await loadNotes();
			loadError = '';
			if (place.kind === 'folder' && !folderOf(place.id)) place = { kind: 'all' };
		} catch (err) {
			loadError = apiErrorText(err);
		}
	}
	onMount(() => void reload());

	// The menu bar of the desktop: Ablage › Neue Notiz, Neuer Ordner.
	registerMenuCommands({
		'notes.new': { run: () => void newNote(), enabled: () => canNew && !busy },
		'notes.newFolder': () => newFolder(''),
	});

	// ---- open, edit, save ----
	let timer: ReturnType<typeof setTimeout> | undefined;
	onDestroy(() => {
		clearTimeout(timer);
		void flush();
	});

	async function open(id: string) {
		await flush();
		selected = id;
		note = null;
		noteError = '';
		editing = false;
		saveState = 'saved';
		if (compact) level = 'content';
		try {
			const n = await getNote(id);
			if (selected !== id) return;
			note = n;
			draft = n.text ?? '';
		} catch (err) {
			noteError = apiErrorText(err);
		}
	}

	function patchList(n: Note) {
		if (!view) return;
		const i = view.notes.findIndex((x) => x.id === n.id);
		const { text: _text, ...meta } = n;
		if (i >= 0) view.notes[i] = meta;
		else view.notes = [meta, ...view.notes];
	}

	function typed() {
		if (!note || note.readOnly) return;
		saveState = 'dirty';
		clearTimeout(timer);
		timer = setTimeout(() => void flush(), 700);
	}

	async function flush() {
		clearTimeout(timer);
		if (!note || saveState !== 'dirty') return;
		const n = note;
		const text = draft;
		saveState = 'saving';
		try {
			const saved = await saveNote(n.id, text, n.rev);
			if (note?.id === n.id) {
				note = { ...saved, text };
				saveState = draft === text ? 'saved' : 'dirty';
				if (saveState === 'dirty') typed();
			}
			patchList(saved);
		} catch (err) {
			if (note?.id !== n.id) return;
			if (err instanceof ApiError && err.code === 'notes_conflict') saveState = 'conflict';
			else {
				saveState = 'error';
				saveError = apiErrorText(err);
			}
		}
	}

	async function reloadNote() {
		if (!note) return;
		const id = note.id;
		saveState = 'saved';
		await open(id);
	}

	async function newNote() {
		await flush();
		busy = true;
		notice = '';
		try {
			const n = await createNote(newIn, '');
			patchList(n);
			query = '';
			hits = null;
			await open(n.id);
			editing = true;
			await tick();
			editor?.focus();
		} catch (err) {
			notice = apiErrorText(err);
		} finally {
			busy = false;
		}
	}

	async function toggleEdit() {
		if (editing) {
			await flush();
			editing = false;
		} else {
			editing = true;
			await tick();
			editor?.focus();
		}
	}

	/** A click on a checkbox of the shown note ticks its line and saves. */
	async function clickedNote(e: MouseEvent) {
		const box = (e.target as HTMLElement | null)?.closest?.(
			'input.n-check',
		) as HTMLInputElement | null;
		if (!box || !note) return;
		if (note.readOnly) {
			e.preventDefault();
			return;
		}
		const line = Number(box.dataset.line);
		const next = toggleLine(draft, line);
		if (next === draft) {
			e.preventDefault();
			return;
		}
		draft = next;
		saveState = 'dirty';
		await flush();
	}

	function insertAt(text: string, lineStart = false) {
		if (!note || note.readOnly) return;
		const el = editor;
		const at = el && editing ? el.selectionStart : draft.length;
		let pos = at;
		if (lineStart) pos = draft.lastIndexOf('\n', at - 1) + 1;
		const before = draft.slice(0, pos);
		const lead = !lineStart && before && !before.endsWith('\n') ? '\n' : '';
		draft = before + lead + text + draft.slice(pos);
		typed();
		if (el && editing) {
			const caret = pos + lead.length + text.length;
			void tick().then(() => {
				el.focus();
				el.setSelectionRange(caret, caret);
			});
		}
	}

	async function addChecklist() {
		if (!editing) await toggleEdit();
		insertAt('- [ ] ', true);
	}
	async function addCode() {
		if (!editing) await toggleEdit();
		insertAt('```\n\n```\n');
	}

	async function upload(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const files = [...(input.files ?? [])];
		input.value = '';
		if (!note || !files.length) return;
		await flush();
		busy = true;
		notice = '';
		try {
			for (const file of files) {
				const a = await attach(note.id, file);
				note.attachments = [...note.attachments, a];
				const image = /^image\/(png|jpeg|gif|webp)$/.test(a.type);
				insertAt(`${image ? '!' : ''}[${a.name.replace(/[[\]]/g, '')}](att:${a.id})\n`);
			}
			await flush();
		} catch (err) {
			notice = apiErrorText(err);
		} finally {
			busy = false;
		}
	}

	async function removeAttachment() {
		const a = askDetach;
		if (!a || !note) return;
		busy = true;
		try {
			await detach(note.id, a.id);
			note.attachments = note.attachments.filter((x) => x.id !== a.id);
			askDetach = null;
		} catch (err) {
			notice = apiErrorText(err);
			askDetach = null;
		} finally {
			busy = false;
		}
	}

	async function togglePin(n: Note) {
		try {
			const saved = await pinNote(n.id, !n.pinned);
			patchList(saved);
			if (note?.id === n.id) note = { ...note, pinned: saved.pinned };
		} catch (err) {
			notice = apiErrorText(err);
		}
	}

	async function moveTo(folder: string) {
		if (!note) return;
		try {
			const saved = await moveNote(note.id, folder);
			patchList(saved);
			note = { ...note, folder: saved.folder };
		} catch (err) {
			notice = apiErrorText(err);
		}
	}

	async function confirmDelete() {
		const n = askDelete;
		if (!n) return;
		busy = true;
		try {
			await deleteNote(n.id);
			askDelete = null;
			if (selected === n.id) {
				selected = '';
				note = null;
				if (compact) level = 'list';
			}
			await reload();
		} catch (err) {
			notice = apiErrorText(err);
			askDelete = null;
		} finally {
			busy = false;
		}
	}

	// ---- search ----
	let searchCtl: AbortController | undefined;
	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	function searched() {
		clearTimeout(searchTimer);
		searchCtl?.abort();
		const q = query.trim();
		if (!q) {
			hits = null;
			return;
		}
		searchTimer = setTimeout(async () => {
			const ctl = new AbortController();
			searchCtl = ctl;
			try {
				const found = await searchNotes(q, ctl.signal);
				if (!ctl.signal.aborted) hits = found;
			} catch (err) {
				if (!ctl.signal.aborted) notice = apiErrorText(err);
			}
		}, 250);
	}

	// ---- folders ----
	function pick(p: Place) {
		place = p;
		query = '';
		hits = null;
		if (compact) level = 'list';
	}
	function newFolder(parent = '') {
		dialogError = '';
		folderName = '';
		folderDialog = { kind: 'new', parent };
	}
	async function saveFolder(e: SubmitEvent) {
		e.preventDefault();
		const d = folderDialog;
		if (!d) return;
		busy = true;
		dialogError = '';
		try {
			if (d.kind === 'new') {
				const f = await createFolder(folderName, d.parent);
				await reload();
				pick({ kind: 'folder', id: f.id });
			} else {
				await renameFolder(d.folder.id, folderName);
				await reload();
			}
			folderDialog = null;
		} catch (err) {
			dialogError = apiErrorText(err);
		} finally {
			busy = false;
		}
	}
	async function askDeleteFolder(f: Folder) {
		try {
			const c = await folderContent(f.id);
			askFolder = { folder: f, ...c };
		} catch (err) {
			notice = apiErrorText(err);
		}
	}
	async function confirmDeleteFolder() {
		const a = askFolder;
		if (!a) return;
		busy = true;
		try {
			await deleteFolder(a.folder.id);
			askFolder = null;
			if (note?.folder && belowOf(folders, a.folder.id).has(note.folder)) {
				selected = '';
				note = null;
			}
			place = { kind: 'all' };
			await reload();
		} catch (err) {
			notice = apiErrorText(err);
			askFolder = null;
		} finally {
			busy = false;
		}
	}
	async function confirmLeave() {
		const a = askLeave;
		if (!a) return;
		busy = true;
		try {
			await leaveShared(a.id.split('.')[0]);
			askLeave = null;
			selected = '';
			note = null;
			place = { kind: 'all' };
			await reload();
		} catch (err) {
			notice = apiErrorText(err);
			askLeave = null;
		} finally {
			busy = false;
		}
	}

	const shownHtml = $derived(
		note
			? noteHtml(draft, note.id, !!note.readOnly, {
					open: t('notes.check.open'),
					done: t('notes.check.done'),
					code: t('notes.code.recognised'),
				})
			: '',
	);
	const saveText = $derived(
		{
			saved: t('notes.save.saved'),
			saving: t('notes.save.saving'),
			dirty: t('notes.save.dirty'),
			conflict: t('notes.save.conflict'),
			error: t('notes.save.error', { error: saveError }),
		}[saveState],
	);
	const ownFolders = $derived(treeOrder(folders.filter((f) => !f.sharedBy)));
	const frameLevel = $derived<FrameLevel>(compact ? level : 'content');
	const isGrantTop = (id: string) => !id.includes('.');
</script>

{#snippet folderRow(f: Folder, depth: number)}
	<li class="frow" style:--depth={depth}>
		<button
			type="button"
			class="side-item"
			class:active={place.kind === 'folder' && place.id === f.id}
			aria-current={place.kind === 'folder' && place.id === f.id ? 'true' : undefined}
			onclick={() => pick({ kind: 'folder', id: f.id })}
			data-folder={f.name}
		>
			<Icon name="folder" size={18} />
			<span class="label"
				>{f.name}{#if f.sharedBy && isGrantTop(f.id)}<small class="sub"
						>{t('notes.sharedBy', { name: f.sharedBy })}{#if f.readOnly}{' · '}{t(
								'notes.readOnly',
							)}{/if}</small
					>{:else if f.shares}<small class="sub"
						>{t(f.shares === 1 ? 'notes.sharedWith.one' : 'notes.sharedWith.other', {
							n: f.shares,
						})}</small
					>{/if}</span
			>
		</button>
		{#if !f.sharedBy || isGrantTop(f.id)}<button
				type="button"
				class="ic"
				aria-expanded={menuFor === f.id}
				title={t('notes.folder.actions')}
				aria-label={t('notes.folder.actionsOf', { name: f.name })}
				onclick={() => (menuFor = menuFor === f.id ? '' : f.id)}
				data-folder-more><Icon name="more" size={18} /></button
			>{/if}
		{#if menuFor === f.id}
			<div class="fmenu" role="group" aria-label={t('notes.folder.actionsOf', { name: f.name })}>
				{#if !f.sharedBy}
					<button
						type="button"
						class="btn small-btn"
						onclick={() => ((menuFor = ''), newFolder(f.id))}
						><Icon name="plus" size={15} />{t('notes.folder.sub')}</button
					>
					<button
						type="button"
						class="btn small-btn"
						onclick={() => ((menuFor = ''), (share = { kind: 'folder', id: f.id, name: f.name }))}
						data-folder-share><Icon name="users" size={15} />{t('notes.share')}</button
					>
					<button
						type="button"
						class="btn small-btn"
						onclick={() => {
							menuFor = '';
							dialogError = '';
							folderName = f.name;
							folderDialog = { kind: 'rename', folder: f };
						}}><Icon name="edit" size={15} />{t('notes.folder.rename')}</button
					>
					<button
						type="button"
						class="btn small-btn btn-danger"
						onclick={() => ((menuFor = ''), void askDeleteFolder(f))}
						><Icon name="trash" size={15} />{t('notes.folder.delete')}</button
					>
				{:else}
					<button
						type="button"
						class="btn small-btn"
						onclick={() => ((menuFor = ''), (askLeave = { id: f.id, name: f.name }))}
						><Icon name="close" size={15} />{t('notes.leave')}</button
					>
				{/if}
			</div>
		{/if}
	</li>
{/snippet}

{#snippet side()}
	<nav class="nside" aria-label={t('notes.side.label')}>
		{#if compact}<h1 class="big">{t('notes.title')}</h1>{/if}
		<ul class="group">
			<li class="frow">
				<button
					type="button"
					class="side-item"
					class:active={place.kind === 'all'}
					aria-current={place.kind === 'all' ? 'true' : undefined}
					onclick={() => pick({ kind: 'all' })}
					data-place="all"
				>
					<Icon name="note" size={18} /><span class="label">{t('notes.side.all')}</span>
					<span class="count">{view?.notes.length ?? ''}</span>
				</button>
			</li>
			{#if hasShared}
				<li class="frow">
					<button
						type="button"
						class="side-item"
						class:active={place.kind === 'shared'}
						onclick={() => pick({ kind: 'shared' })}
						data-place="shared"
					>
						<Icon name="users" size={18} /><span class="label">{t('notes.side.shared')}</span>
						<span class="count">{sharedNotes.length}</span>
					</button>
				</li>
			{/if}
		</ul>
		<div class="ghead">
			<h2>{t('notes.side.folders')}</h2>
			<button type="button" class="btn small-btn" onclick={() => newFolder('')} data-new-folder
				><Icon name="plus" size={15} />{t('notes.folder.new')}</button
			>
		</div>
		{#if own.length}
			<ul class="group">
				{#each own as f (f.id)}{@render folderRow(f, depthOf(folders, f.id))}{/each}
			</ul>
		{:else}
			<p class="muted small none">{t('notes.folder.none')}</p>
		{/if}
		{#if sharedFolders.length}
			<h2 class="gh">{t('notes.side.sharedFolders')}</h2>
			<ul class="group">
				{#each sharedFolders as f (f.id)}{@render folderRow(f, depthOf(folders, f.id))}{/each}
			</ul>
		{/if}
	</nav>
{/snippet}

{#snippet noteRow(n: Note, line?: string)}
	<li>
		<button
			type="button"
			class="nrow"
			class:active={selected === n.id}
			aria-current={selected === n.id ? 'true' : undefined}
			onclick={() => void open(n.id)}
			data-note={n.title}
		>
			<span class="ntitle">{titleOf(n)}</span>
			{#if line}<span class="nline">{line}</span>{/if}
			<span class="meta">
				<span>{when(n.updated)}</span>
				{#if n.folder && folderOf(n.folder)}<span class="tag"
						><Icon name="folder" size={13} />{folderOf(n.folder)?.name}</span
					>{/if}
				{#if n.pinned}<span class="tag"><Icon name="pin" size={13} />{t('notes.pinned')}</span>{/if}
				{#if n.sharedBy}<span class="tag"
						><Icon name="users" size={13} />{t('notes.sharedBy', { name: n.sharedBy })}</span
					>{:else if n.shares}<span class="tag"
						><Icon name="users" size={13} />{t(
							n.shares === 1 ? 'notes.sharedWith.one' : 'notes.sharedWith.other',
							{ n: n.shares },
						)}</span
					>{/if}
				{#if n.readOnly}<span class="tag"><Icon name="eye" size={13} />{t('notes.readOnly')}</span
					>{/if}
				{#if n.attachments.length}<span class="tag"
						><Icon name="clip" size={13} />{n.attachments.length}</span
					>{/if}
			</span>
		</button>
	</li>
{/snippet}

{#snippet listColumn()}
	<div class="nlist" data-notes-list>
		{#if compact}
			<button type="button" class="back" onclick={() => (level = 'side')}
				><Icon name="chevronLeft" size={18} />{t('notes.side.title')}</button
			>
		{/if}
		<div class="lhead">
			<h2 class="lt">{heading}</h2>
			{#if canNew}
				<button
					type="button"
					class="btn btn-primary"
					disabled={busy}
					onclick={() => void newNote()}
					data-new-note><Icon name="newChat" size={16} />{t('notes.new')}</button
				>
			{/if}
		</div>
		<label class="search">
			<Icon name="search" size={17} />
			<input
				type="search"
				placeholder={t('notes.search')}
				aria-label={t('notes.search')}
				bind:value={query}
				oninput={searched}
				data-notes-search
			/>
		</label>
		{#if loadError}
			<p class="notice-error" role="alert">{loadError}</p>
			<button type="button" class="btn" onclick={() => void reload()}>{t('common.retry')}</button>
		{:else if !view}
			<p class="muted" role="status">{t('common.loading')}</p>
		{:else if hits}
			<p class="muted small" role="status">
				{t(hits.length === 1 ? 'notes.hits.one' : 'notes.hits.other', { n: hits.length })}
			</p>
			<ul class="rows">
				{#each hits as h (h.note.id)}{@render noteRow(h.note, h.line)}{/each}
			</ul>
		{:else if !listed.length}
			<p class="muted none">{t(place.kind === 'all' ? 'notes.empty.all' : 'notes.empty.here')}</p>
		{:else}
			{#if pinned.length}
				<h3 class="gh"><Icon name="pin" size={14} />{t('notes.pinnedGroup')}</h3>
				<ul class="rows">
					{#each pinned as n (n.id)}{@render noteRow(n)}{/each}
				</ul>
				{#if rest.length}<h3 class="gh">{t('notes.notesGroup')}</h3>{/if}
			{/if}
			<ul class="rows">
				{#each rest as n (n.id)}{@render noteRow(n)}{/each}
			</ul>
		{/if}
	</div>
{/snippet}

<ColumnFrame
	storage="titanos.notes"
	columns={!compact}
	level={frameLevel}
	class={`notes ${compact ? 'levels' : 'wide'}${standalone ? ' standalone' : ''}`}
	sideClass="n-side"
	listClass="n-list"
	contentClass="n-content"
	sideWidth={{ min: 190, max: 420, fallback: 250 }}
	listWidth={{ min: 240, max: 560, fallback: 320 }}
	contentMin={320}
	foldBelow={860}
	sideResizeLabel={t('notes.resize.side')}
	listResizeLabel={t('notes.resize.list')}
	{side}
	list={listColumn}
	notices={notice ? notices : undefined}
>
	<div class="ncontent" data-note-content>
		{#if compact}
			<button type="button" class="back" onclick={() => void flush().then(() => (level = 'list'))}
				><Icon name="chevronLeft" size={18} />{heading}</button
			>
		{/if}
		{#if noteError}
			<p class="notice-error" role="alert">{noteError}</p>
		{:else if note}
			{@const n = note}
			<div class="toolbar" role="toolbar" aria-label={t('notes.toolbar')}>
				{#if !n.readOnly}
					<button type="button" class="btn" onclick={() => void toggleEdit()} data-edit
						><Icon name={editing ? 'check' : 'edit'} size={16} />{editing
							? t('notes.done')
							: t('notes.edit')}</button
					>
					<button type="button" class="btn" onclick={() => void addChecklist()} data-checklist
						><Icon name="checklist" size={16} />{t('notes.checklist')}</button
					>
					<button type="button" class="btn" onclick={() => void addCode()} data-code
						><Icon name="code" size={16} />{t('notes.codeBlock')}</button
					>
					<button
						type="button"
						class="btn"
						disabled={busy}
						onclick={() => fileInput?.click()}
						data-attach><Icon name="clip" size={16} />{t('notes.attach')}</button
					>
					<input
						type="file"
						multiple
						hidden
						bind:this={fileInput}
						onchange={upload}
						aria-label={t('notes.attach')}
					/>
				{/if}
				<button type="button" class="btn" onclick={() => void togglePin(n)} data-pin
					><Icon name="pin" size={16} />{n.pinned ? t('notes.unpin') : t('notes.pin')}</button
				>
				{#if !n.sharedBy}
					<button
						type="button"
						class="btn"
						onclick={() => (share = { kind: 'note', id: n.id, name: titleOf(n) })}
						data-share><Icon name="users" size={16} />{t('notes.share')}</button
					>
					<label class="move">
						<span>{t('notes.moveTo')}</span>
						<select
							class="nf"
							value={n.folder ?? ''}
							onchange={(e) => void moveTo((e.currentTarget as HTMLSelectElement).value)}
						>
							<option value="">{t('notes.top')}</option>
							{#each ownFolders as f (f.id)}
								<option value={f.id}>{'  '.repeat(depthOf(folders, f.id))}{f.name}</option>
							{/each}
						</select>
					</label>
					<button type="button" class="btn btn-danger" onclick={() => (askDelete = n)} data-delete
						><Icon name="trash" size={16} />{t('notes.delete')}</button
					>
				{:else}
					{#if !n.readOnly && n.folder}
						<button type="button" class="btn btn-danger" onclick={() => (askDelete = n)} data-delete
							><Icon name="trash" size={16} />{t('notes.delete')}</button
						>
					{/if}
					{#if !n.folder}
						<button
							type="button"
							class="btn"
							onclick={() => (askLeave = { id: n.id, name: titleOf(n) })}
							><Icon name="close" size={16} />{t('notes.leave')}</button
						>
					{/if}
				{/if}
			</div>
			<p class="state" role="status" data-save-state={saveState}>
				{#if n.sharedBy}<span
						><Icon name="users" size={14} />{t('notes.sharedBy', {
							name: n.sharedBy,
						})}{#if n.readOnly}{' · '}{t('notes.readOnlyLong')}{/if}</span
					>{/if}
				<span
					>{t('notes.changed', { when: when(n.updated) })}{#if n.by}{' · '}{t('notes.by', {
							name: n.by,
						})}{/if}</span
				>
				{#if !n.readOnly}<span
						class="save"
						class:warn={saveState === 'conflict' || saveState === 'error'}>{saveText}</span
					>{/if}
				{#if saveState === 'conflict'}<button
						type="button"
						class="btn small-btn"
						onclick={() => void reloadNote()}>{t('notes.reloadNote')}</button
					>{/if}
			</p>
			{#if editing && !n.readOnly}
				<textarea
					class="nf editor"
					bind:this={editor}
					bind:value={draft}
					oninput={typed}
					onblur={() => void flush()}
					aria-label={t('notes.text')}
					placeholder={t('notes.placeholder')}
					spellcheck="true"
					data-editor></textarea>
				<p class="muted small hint">{t('notes.mdHint')}</p>
			{:else}
				<!-- The checkboxes inside are the controls; a click on one ticks its line. -->
				<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
				<article class="md" onclick={clickedNote} data-note-view>
					{#if draft.trim()}
						<!-- eslint-disable-next-line svelte/no-at-html-tags -->
						{@html shownHtml}
					{:else}
						<p class="muted">{t('notes.emptyNote')}</p>
					{/if}
				</article>
			{/if}
			{#if n.attachments.length}
				<h3 class="gh">{t('notes.attachments')}</h3>
				<ul class="group atts">
					{#each n.attachments as a (a.id)}
						<li class="att">
							<Icon name={a.type.startsWith('image/') ? 'photo' : 'file'} size={18} />
							<a href={attachmentURL(n.id, a.id, true)} download={a.name} class="aname">{a.name}</a>
							<span class="muted small">{formatBytes(a.size)}</span>
							{#if !n.readOnly}
								<button
									type="button"
									class="ic"
									aria-label={t('notes.detachOf', { name: a.name })}
									title={t('notes.detach')}
									onclick={() => (askDetach = { id: a.id, name: a.name })}
									><Icon name="trash" size={16} /></button
								>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		{:else if selected}
			<p class="muted" role="status">{t('common.loading')}</p>
		{:else}
			<p class="muted none">{t('notes.pick')}</p>
		{/if}
	</div>
</ColumnFrame>

{#snippet notices()}
	<p class="notice-error notice" role="alert">
		{notice}
		<button type="button" class="btn small-btn" onclick={() => (notice = '')}
			>{t('common.close')}</button
		>
	</p>
{/snippet}

{#if folderDialog}
	<Dialog
		title={folderDialog.kind === 'new' ? t('notes.folder.newTitle') : t('notes.folder.renameTitle')}
		locked={busy}
		onclose={() => (folderDialog = null)}
	>
		<form class="dform" onsubmit={saveFolder}>
			<label class="stack">
				<span>{t('notes.folder.name')}</span>
				<!-- svelte-ignore a11y_autofocus -->
				<input class="nf" bind:value={folderName} maxlength="120" autofocus data-folder-name />
			</label>
			{#if dialogError}<p class="notice-error" role="alert">{dialogError}</p>{/if}
			<div class="dialog-actions">
				<button type="button" class="btn" disabled={busy} onclick={() => (folderDialog = null)}
					>{t('common.cancel')}</button
				>
				<button type="submit" class="btn btn-primary" disabled={busy || !folderName.trim()}
					>{t('notes.folder.save')}</button
				>
			</div>
		</form>
	</Dialog>
{/if}

{#if askDelete}
	<Dialog title={t('notes.deleteTitle')} locked={busy} onclose={() => (askDelete = null)}>
		<p>{t('notes.deleteText', { name: titleOf(askDelete) })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (askDelete = null)}
				>{t('common.cancel')}</button
			>
			<button type="button" class="btn btn-danger" disabled={busy} onclick={confirmDelete}
				>{t('notes.delete')}</button
			>
		</div>
	</Dialog>
{/if}

{#if askFolder}
	<Dialog title={t('notes.folder.deleteTitle')} locked={busy} onclose={() => (askFolder = null)}>
		<p>
			{t('notes.folder.deleteText', {
				name: askFolder.folder.name,
				notes: askFolder.notes,
				folders: askFolder.folders,
			})}
		</p>
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (askFolder = null)}
				>{t('common.cancel')}</button
			>
			<button type="button" class="btn btn-danger" disabled={busy} onclick={confirmDeleteFolder}
				>{t('notes.folder.delete')}</button
			>
		</div>
	</Dialog>
{/if}

{#if askLeave}
	<Dialog title={t('notes.leaveTitle')} locked={busy} onclose={() => (askLeave = null)}>
		<p>{t('notes.leaveText', { name: askLeave.name })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (askLeave = null)}
				>{t('common.cancel')}</button
			>
			<button type="button" class="btn btn-danger" disabled={busy} onclick={confirmLeave}
				>{t('notes.leave')}</button
			>
		</div>
	</Dialog>
{/if}

{#if askDetach}
	<Dialog title={t('notes.detachTitle')} locked={busy} onclose={() => (askDetach = null)}>
		<p>{t('notes.detachText', { name: askDetach.name })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" disabled={busy} onclick={() => (askDetach = null)}
				>{t('common.cancel')}</button
			>
			<button type="button" class="btn btn-danger" disabled={busy} onclick={removeAttachment}
				>{t('notes.detach')}</button
			>
		</div>
	</Dialog>
{/if}

{#if share}
	<ShareSheet
		kind={share.kind === 'note' ? 'notes-note' : 'notes-folder'}
		id={share.id}
		name={share.name}
		onclose={() => (share = null)}
		onchanged={() => void reload()}
	/>
{/if}

<style>
	/* Fields in the glass tone: a quiet tint of the text colour, never an
	   opaque dark bar (owner 30.11.2026, "schwarze Balken"). */
	.nf,
	.search {
		background: color-mix(in srgb, var(--text) 9%, transparent);
		border: 1px solid color-mix(in srgb, var(--text) 14%, transparent);
		color: var(--text);
		border-radius: var(--radius-ctl, 10px);
		font: inherit;
	}
	.nf:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 1px;
	}
	select.nf {
		min-height: 36px;
		padding: 0 var(--space-2);
		max-width: 100%;
	}
	input.nf {
		width: 100%;
		min-height: var(--control-height, 40px);
		padding: 0 var(--space-3);
	}
	.nside,
	.nlist,
	.ncontent {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		padding: var(--space-3);
		min-width: 0;
	}
	:global(.standalone) .nside,
	:global(.standalone) .nlist,
	:global(.standalone) .ncontent {
		padding-top: calc(var(--space-3) + env(safe-area-inset-top, 0px));
	}
	.big {
		margin: 0 0 var(--space-2);
		font-size: 1.9rem;
		font-weight: 700;
		color: var(--text);
	}
	.group {
		list-style: none;
		margin: 0;
		padding: 0;
		border-radius: var(--srow-radius, 12px);
		background: var(--srow-bg);
		overflow: clip;
	}
	.group > li + li {
		border-top: 1px solid var(--srow-line);
	}
	.frow {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1);
		padding-left: calc(var(--depth, 0) * 14px);
		min-width: 0;
	}
	.side-item {
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-height: 44px;
		padding: var(--space-2) var(--space-3);
		background: none;
		border: 0;
		color: var(--text);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.side-item.active {
		background: color-mix(in srgb, var(--accent) 16%, transparent);
		font-weight: 600;
		box-shadow: inset 3px 0 0 var(--accent);
	}
	.label {
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		overflow-wrap: break-word;
		hyphens: manual;
	}
	.sub {
		color: var(--text);
		opacity: 0.85;
		font-size: var(--text-sm);
		font-weight: 400;
	}
	.count {
		color: var(--text);
		opacity: 0.8;
		font-size: var(--text-sm);
	}
	.fmenu {
		flex: 1 1 100%;
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1-5, 6px);
		padding: 0 var(--space-3) var(--space-2) calc(var(--space-3) + 26px);
	}
	.ic {
		display: grid;
		place-items: center;
		width: 32px;
		height: 32px;
		border-radius: 8px;
		border: 0;
		background: none;
		color: var(--text);
		cursor: pointer;
	}
	.ic:hover,
	.ic:focus-visible {
		background: color-mix(in srgb, var(--text) 10%, transparent);
	}
	.ghead {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
		margin-top: var(--space-3);
	}
	.ghead h2,
	.gh {
		margin: 0;
		color: var(--text);
		font-size: var(--text-sm);
		font-weight: 600;
		display: flex;
		align-items: center;
		gap: var(--space-1);
	}
	.gh {
		margin-top: var(--space-2);
	}
	.small-btn {
		min-height: 32px;
		padding: 0 var(--space-2);
		font-size: var(--text-sm);
		display: inline-flex;
		align-items: center;
		gap: 4px;
	}
	.lhead {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
	}
	.lt {
		margin: 0;
		font-size: 1.35rem;
		color: var(--text);
		overflow-wrap: break-word;
		min-width: 0;
	}
	.lhead .btn,
	.toolbar .btn {
		display: inline-flex;
		align-items: center;
		gap: var(--space-1-5, 6px);
	}
	.search {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		padding: 0 var(--space-3);
		min-height: 40px;
	}
	.search input {
		flex: 1;
		min-width: 0;
		border: 0;
		background: transparent;
		color: var(--text);
		font: inherit;
		min-height: 38px;
		outline: none;
	}
	.rows {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 2px;
	}
	.nrow {
		width: 100%;
		display: flex;
		flex-direction: column;
		gap: 3px;
		padding: var(--space-2) var(--space-3);
		border: 0;
		border-radius: 10px;
		background: none;
		color: var(--text);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.nrow:hover {
		background: color-mix(in srgb, var(--text) 6%, transparent);
	}
	.nrow.active {
		background: color-mix(in srgb, var(--accent) 18%, transparent);
	}
	.ntitle {
		font-weight: 600;
		overflow-wrap: break-word;
	}
	.nline {
		font-size: var(--text-sm);
		overflow-wrap: break-word;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 2px var(--space-2);
		font-size: var(--text-sm);
		color: var(--text);
		opacity: 0.85;
	}
	.tag {
		display: inline-flex;
		align-items: center;
		gap: 3px;
	}
	.back {
		align-self: flex-start;
		display: inline-flex;
		align-items: center;
		gap: 2px;
		min-height: 40px;
		border: 0;
		background: none;
		color: var(--accent-text, var(--accent));
		font: inherit;
		cursor: pointer;
		padding: 0;
	}
	.toolbar {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
	.move {
		display: inline-flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1-5, 6px);
		font-size: var(--text-sm);
	}
	.state {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		margin: 0;
		font-size: var(--text-sm);
		color: var(--text);
	}
	.state span {
		display: inline-flex;
		align-items: center;
		gap: 4px;
	}
	.save.warn {
		font-weight: 600;
	}
	.editor {
		width: 100%;
		min-height: 360px;
		flex: 1 1 auto;
		padding: var(--space-3);
		resize: vertical;
		line-height: 1.55;
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: var(--text-md, 1rem);
	}
	.hint {
		margin: 0;
		color: var(--text);
		opacity: 0.85;
	}
	.md {
		line-height: 1.6;
		overflow-wrap: break-word;
		min-width: 0;
		color: var(--text);
	}
	.md :global(h1),
	.md :global(h2),
	.md :global(h3) {
		line-height: 1.25;
		margin: 0.6em 0 0.35em;
	}
	.md :global(h1) {
		font-size: 1.55rem;
	}
	.md :global(h2) {
		font-size: 1.25rem;
	}
	.md :global(p) {
		margin: 0 0 0.7em;
	}
	.md :global(ul),
	.md :global(ol) {
		padding-left: 1.4em;
		margin: 0 0 0.7em;
	}
	.md :global(li.n-task) {
		list-style: none;
		margin-left: -1.4em;
	}
	.md :global(li.n-task > p) {
		margin: 0;
	}
	.md :global(li.n-task.done),
	.md :global(li.n-task.done > p) {
		text-decoration: line-through;
		text-decoration-thickness: 1px;
	}
	.md :global(.n-check) {
		width: 19px;
		height: 19px;
		margin: 0 8px 0 0;
		vertical-align: -3px;
		accent-color: var(--accent);
		cursor: pointer;
	}
	.md :global(.n-check:disabled) {
		cursor: default;
	}
	.md :global(a) {
		color: var(--accent-text, var(--accent));
		overflow-wrap: anywhere;
	}
	.md :global(img) {
		max-width: 100%;
		height: auto;
		border-radius: 10px;
	}
	.md :global(blockquote) {
		margin: 0 0 0.7em;
		padding-left: var(--space-3);
		border-left: 3px solid var(--srow-line);
	}
	.md :global(.n-code) {
		position: relative;
		margin: 0 0 0.8em;
		border-radius: 10px;
		background: color-mix(in srgb, var(--text) 8%, transparent);
		border: 1px solid color-mix(in srgb, var(--text) 12%, transparent);
	}
	.md :global(.n-lang) {
		display: block;
		padding: 4px var(--space-3) 0;
		font-size: var(--text-sm);
		color: var(--text);
		opacity: 0.85;
	}
	.md :global(.n-code pre) {
		margin: 0;
		padding: var(--space-2) var(--space-3) var(--space-3);
		overflow-x: auto;
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: 0.92em;
		line-height: 1.5;
	}
	.md :global(code) {
		font-family: var(--font-mono, ui-monospace, monospace);
	}
	.md :global(:not(pre) > code) {
		font-size: 0.9em;
		background: color-mix(in srgb, var(--text) 9%, transparent);
		padding: 1px 5px;
		border-radius: 5px;
		overflow-wrap: anywhere;
	}
	/* The colours of the code (lib/code-highlight.ts), mixed with the text
	   colour so they hold on a light and a dark theme. */
	.md :global(.t-c) {
		color: color-mix(in srgb, var(--text) 70%, transparent);
		font-style: italic;
	}
	.md :global(.t-a) {
		color: color-mix(in srgb, #c76a2c 70%, var(--text));
	}
	.md :global(.t-s) {
		color: color-mix(in srgb, #3e8f3b 70%, var(--text));
	}
	.md :global(.t-k) {
		color: color-mix(in srgb, #3f73d6 70%, var(--text));
	}
	.md :global(.t-n),
	.md :global(.t-v) {
		color: color-mix(in srgb, #8d4fc9 70%, var(--text));
	}
	.md :global(.n-table) {
		overflow-x: auto;
		margin: 0 0 0.8em;
	}
	.md :global(table) {
		border-collapse: collapse;
	}
	.md :global(th),
	.md :global(td) {
		border: 1px solid var(--srow-line);
		padding: 4px 8px;
		text-align: start;
	}
	.atts {
		margin-top: var(--space-1);
	}
	.att {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-2) var(--space-3);
		min-height: 44px;
	}
	.aname {
		flex: 1 1 10rem;
		min-width: 0;
		overflow-wrap: anywhere;
		color: var(--accent-text, var(--accent));
	}
	.none {
		margin: var(--space-3) 0;
	}
	.muted {
		color: var(--text);
		opacity: 0.85;
	}
	.notice {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		margin: var(--space-2) var(--space-3);
	}
	.dform {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.stack {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
	}
	:global(.levels) .toolbar .btn {
		min-height: 40px;
	}
</style>
