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
	import { kyceVisible } from '#lib/kyce/visible.ts';
	import ActionMenu from './ActionMenu.svelte';
	import type { NotesDisplay } from './display.ts';
	import DocumentTable from './DocumentTable.svelte';
	import { documentPieces, type Piece } from './document.ts';
	import NoteTool from './NoteBlock.svelte';
	import QuickWorkspace from './QuickWorkspace.svelte';
	import { remapNoteAttachment } from './markdown.ts';
	import {
		loadShortcuts,
		updateShortcut,
		matchesFilter,
		type OpenTask,
		type Shortcut,
		type QuickView,
	} from './workspace.ts';
	import {
		newBlock,
		replaceBlock,
		asFence,
		blockTypes,
		blockIcons,
		type NoteBlock,
		type BlockRange,
	} from './blocks.ts';
	import { readSelection, watchSelection, type NoteSelection } from './selection.ts';
	import FormatSheet, { type Format } from './FormatSheet.svelte';
	import NoteSwitcher from './NoteSwitcher.svelte';
	import { rowMenu } from './row-menu.ts';
	import { changeTask, taskText, type Task, type TaskChange } from './checklist.ts';
	import type { IconName } from '#lib/components/Icon.svelte';
	import { onDestroy, onMount, tick } from 'svelte';
	import ColumnFrame, { type FrameLevel } from '#lib/components/ColumnFrame.svelte';
	import { notesHandheld, notesLandscape } from '#lib/notes-app.ts';
	import { inWindow } from '#lib/desktop/frame.ts';
	import { pagePath } from '#lib/page-title.svelte.ts';
	import { compactView } from '#lib/components/compact.svelte.ts';
	import Dialog from '#lib/components/Dialog.svelte';
	import Icon from '#lib/components/Icon.svelte';
	import { formatBytes, formatDateTime } from '#lib/format.ts';
	import { apiErrorText, t, type MessageKey } from '#lib/i18n/index.svelte.ts';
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
		getVersion,
		attachEncrypted,
		attachmentBytes,
		lockNote,
		saveLockedNote,
		unlockNote,
		type Attachment,
		getPreview,
		exportURL,
		importNotes,
		loadBacklinks,
		loadTrash,
		emptyTrash,
		restoreNote,
		setTemplate,
		listVersions,
		type Version,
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
	import { guessLanguage, headingsOf, inlineNote, rich, renderedNote } from './markdown.ts';
	import { highlight } from '#lib/code-highlight.ts';
	import {
		b64,
		decryptBytes,
		decryptText,
		encryptBytes,
		encryptText,
		ensurePepper,
		keyID,
		loadKeyring,
		lockPossible,
		newNoteKey,
		newPrfSalt,
		newRecoveryKey,
		passkeyPRF,
		saveKeyring,
		unb64,
		unwrapKey,
		wrapKey,
		type Keyring,
		type Wrap,
		type WrapKind,
	} from './lock.ts';
	import { saveBlob } from '#lib/api.ts';
	import { clearLockedDraft, keepLockedDraft, readLockedDraft } from './locked-draft.ts';
	import {
		codeEdit,
		typeEdit,
		textSizes,
		type TextFont,
		enterEdit,
		lineEdit,
		pasteEdit,
		paragraphEdit,
		tableAt,
		tableEdit,
		wrapEdit,
		type Edit,
		type Table,
	} from './editing.ts';
	import NavigationGuard from '#lib/operations/NavigationGuard.svelte';
	import KycePanel from '#lib/kyce-app/KycePanel.svelte';
	import { session } from '#lib/session.svelte.ts';

	let {
		standalone = false,
		display,
		changeDisplay,
	}: {
		standalone?: boolean;
		display: NotesDisplay;
		changeDisplay: (next: NotesDisplay) => void;
	} = $props();

	type Place =
		| { kind: 'all' }
		| { kind: 'shared' }
		| { kind: 'folder'; id: string }
		| { kind: 'filter'; query: string }
		| { kind: 'trash' }
		| { kind: 'tag'; tag: string };

	const handheld = $derived(!inWindow && notesHandheld.current);
	const landscape = $derived(handheld && notesLandscape.current);
	const compact = $derived(handheld || compactView());
	let toolbarWidth = $state(0);
	// The toolbar changes its own height when its available width crosses a breakpoint.
	// Apply the new layout on the next frame, after ResizeObserver finishes delivery.
	function measureToolbar(el: HTMLElement) {
		let frame = 0;
		toolbarWidth = el.clientWidth;
		const observer = new ResizeObserver(() => {
			if (el.clientWidth === toolbarWidth || frame) return;
			frame = requestAnimationFrame(() => {
				frame = 0;
				toolbarWidth = el.clientWidth;
			});
		});
		observer.observe(el);
		return {
			destroy() {
				observer.disconnect();
				cancelAnimationFrame(frame);
			},
		};
	}

	const condensedTools = $derived(compact || (toolbarWidth > 0 && toolbarWidth < 540));
	let asideAvailable = $state(false);
	let view = $state<NotesView | null>(null);
	let loadError = $state('');
	let place = $state<Place>({ kind: 'all' });
	let level = $state<FrameLevel>('list');
	let selected = $state('');
	let note = $state<Note | null>(null);
	let noteError = $state('');
	let draft = $state('');
	let editing = $state(false);
	let sourceMode = $state(false);
	let docOffset = $state(0);
	let inlineField = $state<HTMLInputElement | null>(null);
	let saveState = $state<'saved' | 'saving' | 'dirty' | 'conflict' | 'error'>('saved');
	let saveError = $state('');
	let pendingWrite: Promise<void> | null = null;
	/** The note being locked or unlocked: its saves wait, they need the new form. */
	let locking: { id: string; done: Promise<void> } | null = null;
	let manualDraft = false;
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

	// 1.58 (PLAN §146): saving by hand unless "Automatisch speichern" is on
	// (per device), the question before a note with changes is left, the ⋯
	// menu, the context menu, undo/redo and the earlier versions.
	const AUTOSAVE_KEY = 'titanos.notes.autosave';
	function readAutosave(): boolean {
		try {
			return localStorage.getItem(AUTOSAVE_KEY) === '1';
		} catch {
			return false;
		}
	}
	let autosave = $state(readAutosave());
	function setAutosave(on: boolean) {
		autosave = on;
		try {
			if (on) localStorage.setItem(AUTOSAVE_KEY, '1');
			else localStorage.removeItem(AUTOSAVE_KEY);
		} catch {
			// a private window: the choice holds until the page is left
		}
		if (on) void flush('explicit');
	}
	let settingsOpen = $state(false);
	let moreOpen = $state(false);
	let switcherOpen = $state(false);
	let formatSelection = $state<{ id: string; start: number; end: number } | null>(null);

	function showSwitcher() {
		moreOpen = false;
		ctx = null;
		switcherOpen = true;
	}
	async function switchTo(id: string) {
		switcherOpen = false;
		await tick();
		await open(id);
		if (note?.id !== id) return;
		if (!listed.some((n) => n.id === id) || query) {
			pick(note.folder ? { kind: 'folder', id: note.folder } : { kind: 'all' });
		}
		if (compact) level = 'content';
	}
	function showFormats() {
		if (note && editing) formatSelection = { id: note.id, ...caret() };
	}
	function applyType(font: TextFont, size: number) {
		const range = formatSelection ?? (note ? { id: note.id, ...caret() } : null);
		formatSelection = null;
		if (
			!range ||
			range.id !== note?.id ||
			!editing ||
			sealed ||
			note?.readOnly ||
			saveState === 'conflict'
		)
			return;
		applyEdit(typeEdit(draft, range.start, range.end, font, size));
	}
	function applyFormat(f: Format) {
		const sel = formatSelection;
		formatSelection = null;
		if (
			!sel ||
			sel.id !== note?.id ||
			!editing ||
			sealed ||
			note?.readOnly ||
			saveState === 'conflict'
		)
			return;
		const inline = f.id === 'bold' || f.id === 'italic' || f.id === 'strike';
		applyEdit(
			inline
				? wrapEdit(draft, sel.start, sel.end, f.mark)
				: paragraphEdit(draft, sel.start, sel.end, f.mark),
		);
	}
	let ctx = $state<{ x: number; y: number; view: boolean; quote?: string } | null>(null);
	let askSave = $state<{ title: string; done: (go: boolean) => void } | null>(null);
	let moveDialog = $state<string | null>(null);
	let versions = $state<{ list: Version[] | null; shown: Version | null; error: string } | null>(
		null,
	);
	let pasted = $state<{ lang: string } | null>(null);
	let pastedTimer: ReturnType<typeof setTimeout> | undefined;
	// Undo and redo of the editor (the browser's own undo is lost when a
	// button changes the text): up to 200 steps while the note is open.
	type Snap = { text: string; start: number; end: number };
	let undoStack: Snap[] = [];
	let redoStack = $state<Snap[]>([]);
	let undoCount = $state(0);
	let lastSnap = 0;
	let prevDraft = '';
	function caret(): { start: number; end: number } {
		if (structured && !sourceMode && inlineField?.isConnected && !editor?.isConnected) {
			const sourceOffset = (pos: number) =>
				inlineField?.hasAttribute('data-doc-cell')
					? pos + (inlineField.value.slice(0, pos).match(/\|/g)?.length ?? 0)
					: pos;
			return {
				start: docOffset + sourceOffset(inlineField.selectionStart ?? 0),
				end: docOffset + sourceOffset(inlineField.selectionEnd ?? 0),
			};
		}
		return {
			start: editor?.isConnected
				? Number(editor.dataset.docOffset ?? 0) + editor.selectionStart
				: structured && !sourceMode
					? docOffset
					: draft.length,
			end: editor?.isConnected
				? Number(editor.dataset.docOffset ?? 0) + editor.selectionEnd
				: structured && !sourceMode
					? docOffset
					: draft.length,
		};
	}
	function snapshot(text: string, force = false) {
		const now = Date.now();
		if (!force && now - lastSnap < 900 && undoStack.length) return;
		lastSnap = now;
		undoStack.push({ text, ...caret() });
		if (undoStack.length > 200) undoStack.shift();
		undoCount = undoStack.length;
		redoStack = [];
	}
	function resetHistory() {
		undoStack = [];
		redoStack = [];
		undoCount = 0;
		lastSnap = 0;
		prevDraft = draft;
	}
	function place2(snap: { start: number; end: number }) {
		void tick().then(() => {
			if (structured && !sourceMode) {
				const pos = snap.start;
				const piece = pieces.findIndex((p) => p.kind === 'text' && pos >= p.start && pos <= p.end);
				if (piece >= 0) void writePiece(piece, snap);
				else {
					const p = pieces.find((p) => pos >= p.start && pos <= p.end);
					const target =
						p &&
						document.querySelector<HTMLElement>(
							'[data-doc-line="' + p.from + '"] :is([data-doc-task],[data-doc-cell])',
						);
					target?.focus();
				}
				return;
			}
			if (editor?.isConnected) {
				editor.focus();
				editor.setSelectionRange(snap.start, snap.end);
				grow();
			}
		});
	}
	function applyEdit(e: Edit) {
		if (!note || note.readOnly || note.trashed || sealed || saveState === 'conflict') return;
		snapshot(draft, true);
		draft = e.text;
		prevDraft = draft;
		lastSnap = 0;
		typed(false);
		place2(e);
	}
	function undo() {
		const snap = undoStack.pop();
		if (!snap) return;
		redoStack = [...redoStack, { text: draft, ...caret() }];
		undoCount = undoStack.length;
		draft = snap.text;
		prevDraft = draft;
		lastSnap = 0;
		const commit = !editing && !manualDraft;
		typed(false);
		if (commit) {
			manualDraft = false;
			void flush('task');
		}
		place2(snap);
	}
	function redo() {
		const snap = redoStack.at(-1);
		if (!snap) return;
		redoStack = redoStack.slice(0, -1);
		undoStack.push({ text: draft, ...caret() });
		undoCount = undoStack.length;
		draft = snap.text;
		prevDraft = draft;
		lastSnap = 0;
		const commit = !editing && !manualDraft;
		typed(false);
		if (commit) {
			manualDraft = false;
			void flush('task');
		}
		place2(snap);
	}
	/** The editor is as high as its text: the whole note scrolls, never a small box. */
	function grow() {
		const el = editor;
		if (!el) return;
		el.style.height = 'auto';
		el.style.height = el.scrollHeight + 2 + 'px';
	}
	$effect(() => {
		void draft;
		void editing;
		void tick().then(grow);
	});
	const dirty = $derived(
		saveState === 'dirty' || saveState === 'error' || saveState === 'conflict',
	);
	/** The last save failed: until one succeeds the text is only in this page. */
	let saveFailed = $state(false);
	// Leaving the page asks: "Automatisch speichern" saves on the way out only
	// what the NAS takes.
	const unsaved = $derived(
		saveState === 'conflict' ||
			(saveState === 'dirty' && !autosave) ||
			(saveFailed && saveState !== 'saved'),
	);
	/** Before another note, a new one or the way back: save, drop or stay. */
	async function leaveNote(): Promise<boolean> {
		if (pendingWrite) await flush();
		if (!note || !dirty) return true;
		if (autosave && saveState === 'dirty') {
			await flush();
			return !dirty;
		}
		const first = draft
			.split('\n')[0]
			.replace(/^#+\s*/, '')
			.trim();
		return new Promise((done) => (askSave = { title: first || t('notes.untitled'), done }));
	}
	async function backToList() {
		const id = note?.id;
		if (!(await leaveNote()) || note?.id !== id) return;
		if (noteKey) forgetPlain();
		level = 'list';
	}
	function closeSelected() {
		forgetPlain();
		manualDraft = false;
		saveState = 'saved';
		selected = '';
		note = null;
	}
	async function answerSave(kind: 'save' | 'drop' | 'stay') {
		const a = askSave;
		askSave = null;
		if (!a) return;
		if (kind === 'save') {
			await flush('explicit');
			a.done(saveState === 'saved');
		} else if (kind === 'drop') {
			saveState = 'saved';
			if (note) {
				if (note.locked) clearLockedDraft(lockUser(), note.id);
				draft = savedPlain;
			}
			a.done(true);
		} else a.done(false);
	}
	let share = $state<{ kind: 'note' | 'folder'; id: string; name: string } | null>(null);

	type Action = {
		label: string;
		icon: IconName;
		run: () => void;
		danger?: boolean;
		disabled?: boolean;
	};
	let objectMenu = $state<{ label: string; x: number; y: number; actions: Action[] } | null>(null);
	let menuPoint = $state({ x: 8, y: 8 });
	let sortPoint = $state<{ x: number; y: number } | null>(null);
	let templatePoint = $state({ x: 8, y: 8 });
	let taskForm = $state<{
		item: Task | null;
		kind: 'add' | 'edit';
		source: string;
		id: string;
	} | null>(null);
	let taskValue = $state('');
	let taskAdded = $state('');
	let taskField = $state<HTMLInputElement>();
	let moveID = '';
	function anchor(e: MouseEvent) {
		const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
		return { x: rect.left, y: rect.bottom };
	}
	function taskRange(el: Element | null): Task | undefined {
		if (!(el instanceof HTMLElement) || el.dataset.object !== 'task') return;
		return { start: Number(el.dataset.start), end: Number(el.dataset.end) };
	}
	function taskChanged(next: string) {
		if (
			!note ||
			note.readOnly ||
			note.trashed ||
			sealed ||
			next === draft ||
			saveState === 'conflict'
		)
			return;
		snapshot(draft, true);
		draft = prevDraft = next;
		touchIdle();
		saveState = 'dirty';
		if (!manualDraft || autosave) void flush('task');
	}
	function editTask(item: Task | null, kind: 'edit' | 'add') {
		if (!note || note.readOnly || note.trashed || sealed || saveState === 'conflict') return;
		taskForm = { item, kind, source: draft, id: note.id };
		taskValue = kind === 'edit' && item ? taskText(draft.split('\n')[item.start]) : '';
		taskAdded = '';
	}
	function appendTask() {
		const nodes = document.querySelectorAll('[data-note-view] li.n-task:not(li.n-task li.n-task)');
		const last = nodes[nodes.length - 1];
		const item = taskRange(last);
		editTask(
			item ?? null,
			item && !taskText(draft.split('\n')[item.start]).trim() ? 'edit' : 'add',
		);
	}
	function submitTask(another = false) {
		const form = taskForm;
		const value = taskValue.trim();
		if (
			!form ||
			!value ||
			note?.id !== form.id ||
			form.source !== draft ||
			saveState === 'conflict'
		)
			return;
		const placeholder = form.item && !taskText(draft.split('\n')[form.item.start]).trim();
		const next = form.item
			? changeTask(draft, form.item, form.kind, value)
			: draft.trimEnd() + (draft.trim() ? '\n\n' : '') + '- [ ] ' + value;
		taskChanged(next);
		if (another && (form.kind === 'add' || placeholder)) {
			const lines = next.split('\n');
			let start = form.item?.start ?? lines.length - 1;
			if (form.item && form.kind === 'add') {
				start = form.item.end;
				const old = form.source.split('\n');
				while (start > form.item.start + 1 && !old[start - 1].trim()) start--;
			}
			taskForm = { item: { start, end: start + 1 }, kind: 'add', source: next, id: form.id };
			taskValue = '';
			taskAdded = t('notes.task.added') + ' · ' + value;
			taskField?.focus();
		} else taskForm = null;
	}
	function menuButton(e: MouseEvent, target?: HTMLElement) {
		const row = target ?? (e.currentTarget as HTMLElement).closest<HTMLElement>('[data-object]');
		if (!row) return;
		const point = target ? { x: e.clientX, y: e.clientY } : anchor(e);
		openObject(row, point.x, point.y);
	}
	function openMove(n: Note) {
		moveID = n.id;
		moveDialog = n.folder ?? '';
	}
	function openObject(row: HTMLElement, x: number, y: number) {
		const actions: Action[] = [];
		const add = (
			key: MessageKey,
			icon: IconName,
			run: () => void,
			danger = false,
			disabled = false,
		) => actions.push({ label: t(key), icon, run, danger, disabled });
		let label = '';
		if (row.dataset.object === 'task') {
			const item = taskRange(row);
			if (!item || !note || note.readOnly || note.trashed || sealed || saveState === 'conflict')
				return;
			const source = draft;
			const id = note.id;
			label = taskText(source.split('\n')[item.start]) || t('notes.task.empty');
			const prev = taskRange(row.previousElementSibling),
				next = taskRange(row.nextElementSibling);
			const act = (kind: TaskChange, sibling?: Task) => {
				if (id === note?.id && draft === source)
					taskChanged(changeTask(source, item, kind, '', sibling));
			};
			add('notes.task.edit', 'edit', () => editTask(item, 'edit'));
			add('notes.task.add', 'plus', () => editTask(item, 'add'));
			add('notes.task.up', 'arrowUp', () => act('up', prev), false, !prev);
			add('notes.task.down', 'arrowDown', () => act('down', next), false, !next);
			add('notes.task.copy', 'copy', () => act('copy'));
			add('notes.delete', 'trash', () => act('remove'), true);
		} else if (row.dataset.object === 'note') {
			const n = (place.kind === 'trash' ? trash?.notes : view?.notes)?.find(
				(n) => n.id === row.dataset.id,
			);
			if (!n) return;
			label = titleOf(n);
			add('notes.open', 'fileText', () => void open(n.id));
			if (n.trashed) {
				add('notes.trash.restore', 'undo', () => void restore(n));
				add(
					'notes.trash.forever',
					'trash',
					() => {
						askDelete = n;
					},
					true,
				);
			} else {
				add(n.pinned ? 'notes.unpin' : 'notes.pin', 'pin', () => void togglePin(n));
				if (!n.locked)
					add('notes.copyLink', 'link', async () => {
						try {
							await navigator.clipboard.writeText('[[' + titleOf(n) + ']]');
						} catch {
							notice = t('notes.ctx.clipboard');
						}
					});
				if (!n.sharedBy) {
					add('notes.move', 'folder', () => openMove(n));
					if (!n.locked)
						add('notes.share', 'users', () => {
							share = { kind: 'note', id: n.id, name: label };
						});
				}
				if (!n.sharedBy || (!n.readOnly && n.folder))
					add('notes.trash.action', 'trash', () => void toTrash(n), true);
				else if (!n.folder)
					add('notes.leave', 'close', () => {
						askLeave = { id: n.id, name: label };
					});
			}
		} else if (row.dataset.object === 'folder') {
			const f = folderOf(row.dataset.id);
			if (!f) return;
			label = f.name;
			if (!f.sharedBy) {
				add('notes.folder.sub', 'plus', () => newFolder(f.id));
				add('notes.folder.rename', 'edit', () => {
					dialogError = '';
					folderName = f.name;
					folderDialog = { kind: 'rename', folder: f };
				});
				add('notes.share', 'users', () => {
					share = { kind: 'folder', id: f.id, name: f.name };
				});
				add('notes.folder.delete', 'trash', () => void askDeleteFolder(f), true);
			} else if (isGrantTop(f.id))
				add('notes.leave', 'close', () => {
					askLeave = { id: f.id, name: f.name };
				});
		} else if (row.dataset.object === 'file') {
			const n = note,
				a = n?.attachments.find((a) => a.id === row.dataset.id);
			if (!n || !a || sealed) return;
			label = a.name;
			if (TEXT_EXT.test(a.name) && a.size <= 256 * 1024)
				add('notes.file.view', 'eye', () => void viewText(n.id, a));
			add('notes.file.download', 'download', () =>
				row.querySelector<HTMLElement>('.aname')?.click(),
			);
			if (!n.readOnly && !n.trashed)
				add(
					'notes.detach',
					'trash',
					() => {
						askDetach = { id: a.id, name: a.name };
					},
					true,
				);
		}
		if (actions.length) {
			moreOpen = false;
			tplOpen = false;
			ctx = null;
			objectMenu = { label, x, y, actions };
		}
	}

	const folders = $derived(view?.folders ?? []);
	const own = $derived(treeOrder(folders.filter((f) => !f.sharedBy)));
	const sharedFolders = $derived(treeOrder(folders.filter((f) => !!f.sharedBy)));
	const sharedNotes = $derived((view?.notes ?? []).filter((n) => n.sharedBy && !n.folder));
	const hasShared = $derived(sharedFolders.length > 0 || sharedNotes.length > 0);
	const folderOf = (id?: string) => (id ? folders.find((f) => f.id === id) : undefined);
	const current = $derived(place.kind === 'folder' ? folderOf(place.id) : undefined);
	const folderPath = $derived.by(() => {
		const path: Folder[] = [];
		let folder = current;
		while (folder && !path.some((f) => f.id === folder?.id)) {
			path.unshift(folder);
			folder = folderOf(folder.parent);
		}
		return path;
	});
	const notebook = $derived(folderPath[0]);
	const sections = $derived(notebook ? folders.filter((f) => f.parent === notebook.id) : []);

	// 1.60 (PLAN §147): the Papierkorb, #tags, the order of the list, the
	// table of contents and the notes that link here.
	let trash = $state<{ notes: Note[]; days: number } | null>(null);
	async function loadTrashNow() {
		try {
			trash = await loadTrash();
		} catch (err) {
			notice = apiErrorText(err);
		}
	}
	const prefRead = (key: string, fallback: string) => {
		try {
			return localStorage.getItem(key) ?? fallback;
		} catch {
			return fallback;
		}
	};
	const prefWrite = (key: string, value: string) => {
		try {
			localStorage.setItem(key, value);
		} catch {
			// a private window: holds until the page is left
		}
	};
	let quickView = $state<QuickView | null>(null),
		shortcuts = $state<Shortcut[]>([]),
		recentIDs = $state<string[]>([]);
	const quickViews = ['tasks', 'marks', 'recent', 'filters'] as const;
	const quickIcons = {
		tasks: 'checklist',
		marks: 'star',
		recent: 'clock',
		filters: 'filter',
	} as const;
	const recentKey = () => 'titanos.notes.recent.' + (session.data?.user?.name ?? '');
	let workspaceWrite = 0;
	let workspaceQueue: Promise<void> = Promise.resolve();
	async function refreshWorkspace() {
		const at = workspaceWrite;
		try {
			const entries = await loadShortcuts();
			if (workspaceWrite === at) shortcuts = entries;
		} catch (err) {
			notice = apiErrorText(err);
		}
	}
	onMount(() => {
		try {
			const ids: unknown = JSON.parse(prefRead(recentKey(), '[]'));
			if (Array.isArray(ids))
				recentIDs = ids.filter((x): x is string => typeof x === 'string').slice(0, 30);
		} catch {
			/* No saved history. */
		}
		void refreshWorkspace();
	});
	function rememberNote(id: string) {
		recentIDs = [id, ...recentIDs.filter((n) => n !== id)].slice(0, 30);
		prefWrite(recentKey(), JSON.stringify(recentIDs));
	}
	async function modifyShortcut(e: Shortcut, remove = false) {
		++workspaceWrite;
		const write = workspaceQueue.then(async () => {
			shortcuts = await updateShortcut(e, remove);
		});
		workspaceQueue = write.catch(() => {});
		await write;
	}
	function isMarked(id: string, target = '') {
		return shortcuts.some(
			(e) => e.kind === 'bookmark' && e.note === id && (e.target ?? '') === target,
		);
	}
	async function mark(id: string, target = '') {
		moreOpen = false;
		try {
			await modifyShortcut(
				{ kind: 'bookmark', note: id, ...(target ? { target } : {}) },
				isMarked(id, target),
			);
		} catch (err) {
			notice = apiErrorText(err);
		}
	}
	function showQuick(v: QuickView) {
		quickView = v;
		moreOpen = false;
		ctx = null;
		void refreshWorkspace();
	}
	async function jumpQuick(id: string, target = '') {
		quickView = null;
		await tick();
		await switchTo(id);
		if (note?.id !== id || !target) return;
		editing = false;
		sourceMode = false;
		await tick();
		const item = target.startsWith('line:')
			? document.querySelector<HTMLElement>(
					'[data-note-view] .n-task[data-start="' + Number(target.slice(5)) + '"]',
				)
			: Array.from(document.querySelectorAll<HTMLElement>('[data-block-ref]')).find(
					(el) => el.dataset.blockRef === target,
				);
		if (item) {
			item.scrollIntoView({ block: 'center' });
			item.focus({ preventScroll: true });
		}
	}
	async function completeQuick(row: OpenTask) {
		if (row.note.readOnly || row.note.locked) return;
		const n = await getNote(row.note.id);
		if (n.readOnly || n.locked || n.trashed || n.rev !== row.note.rev)
			throw new ApiError(409, 'conflict', 'note changed');
		if (note?.id === n.id) {
			if (draft.split('\n')[row.line] !== row.raw || note.rev !== n.rev)
				throw new ApiError(409, 'conflict', 'note changed');
			taskChanged(toggleLine(draft, row.line));
			// A user's manual draft must be saved together with its other edits.
			if (pendingWrite) await pendingWrite;
			if (saveState === 'conflict' || saveState === 'error')
				throw new ApiError(409, 'conflict', 'note changed');
		} else {
			if (!n.text || n.text.split('\n')[row.line] !== row.raw)
				throw new ApiError(409, 'conflict', 'note changed');
			patchList(await saveNote(n.id, toggleLine(n.text, row.line), n.rev));
		}
	}
	let sortBy = $state(prefRead('titanos.notes.sort', 'updated'));
	let tocOn = $state(prefRead('titanos.notes.toc', '1') === '1');
	function setSort(v: string) {
		sortBy = v;
		prefWrite('titanos.notes.sort', v);
	}
	function setToc(on: boolean) {
		tocOn = on;
		prefWrite('titanos.notes.toc', on ? '1' : '0');
	}
	const allTags = $derived.by(() => {
		const count = new Map<string, number>();
		for (const n of view?.notes ?? [])
			for (const tag of n.tags ?? []) count.set(tag, (count.get(tag) ?? 0) + 1);
		return [...count].sort((a, b) => a[0].localeCompare(b[0])).map(([tag, n]) => ({ tag, n }));
	});
	const ownTemplates = $derived((view?.notes ?? []).filter((n) => n.template && !n.sharedBy));
	let backlinks = $state<Note[]>([]);
	// 1.63 (PLAN §147): the Agent beside the open note (never a locked one).
	let agentOpen = $state(false);
	// 1.95: also while Kyce is stopped or off: the field says why.
	// 1.98: hidden with Kyce (kyce/visible.ts).
	const withAgent = $derived(
		kyceVisible && !!(session.services?.kyce || session.services?.kyceApp),
	);
	let readingSurface = $state<HTMLElement>();
	let partEditor = $state<HTMLTextAreaElement>();
	let passage = $state<NoteSelection | null>(null);
	let agentQuote = $state('');
	$effect(() => {
		const surface = editing
			? (editor ?? inlineField ?? readingSurface)
			: (partEditor ?? readingSurface);
		if (withAgent && note?.id && !isLocked && !note.trashed && !agentOpen && surface) {
			return watchSelection(surface, (s) => (passage = s));
		}
	});
	function askPassage(text: string) {
		if (!withAgent || !note || isLocked || note.trashed || !text.trim()) return;
		ctx = null;
		passage = null;
		agentQuote = text;
		agentOpen = true;
	}
	function closeAgent() {
		agentOpen = false;
		agentQuote = '';
	}
	// 1.61 (PLAN §147): cards of links (per device, on by default), small
	// text files to read in the note, export, import, print as PDF.
	let previewOn = $state(prefRead('titanos.notes.preview', '1') === '1');
	function setPreview(on: boolean) {
		previewOn = on;
		prefWrite('titanos.notes.preview', on ? '1' : '0');
	}
	/** Fills the cards of the links that stand alone (markdown.ts marks them). */
	function linkCards(el: HTMLElement, _render: [string, boolean]) {
		const originals = new WeakMap<HTMLAnchorElement, HTMLAnchorElement>();
		const fill = () => {
			if (!previewOn || note?.locked) {
				for (const card of el.querySelectorAll<HTMLAnchorElement>('a.n-card')) {
					const original = originals.get(card);
					if (original) card.replaceWith(original);
				}
				return;
			}
			for (const a of el.querySelectorAll<HTMLAnchorElement>('a[data-card="1"]')) {
				a.dataset.card = 'loading';
				const href = a.href;
				void getPreview(href).then((p) => {
					if (!previewOn || note?.locked) {
						a.dataset.card = '1';
						return;
					}
					if (!p || !a.isConnected) {
						a.dataset.card = 'none';
						return;
					}
					const card = document.createElement('a');
					card.className = 'n-card';
					card.href = href;
					card.target = '_blank';
					card.rel = 'noopener noreferrer';
					if (p.image) {
						const img = document.createElement('img');
						img.src = p.image;
						img.alt = '';
						card.append(img);
					}
					const text = document.createElement('span');
					const title = document.createElement('b');
					title.textContent = p.title;
					const site = document.createElement('small');
					site.textContent = p.site;
					text.append(title, site);
					if (p.description) {
						const d = document.createElement('span');
						d.textContent = p.description;
						text.append(d);
					}
					card.append(text);
					a.dataset.card = '1';
					originals.set(card, a);
					a.replaceWith(card);
				});
			}
		};
		fill();
		return { update: () => void tick().then(fill) };
	}
	// ---- locked notes (1.62, PLAN §147; lock.ts) ----
	// The note key lives only here, only while one locked note is open: it
	// goes when the note is left, after 5 minutes without input and with
	// the page. The plain text of a locked note never goes to the NAS.
	let noteKey = $state<Uint8Array<ArrayBuffer> | null>(null);
	const isLocked = $derived(!!note?.locked);
	const sealed = $derived(isLocked && !noteKey);
	const lockUser = () => session.data?.user?.name ?? '';
	let savedPlain = '';
	let idleTimer: ReturnType<typeof setTimeout> | undefined;
	function touchIdle() {
		clearTimeout(idleTimer);
		if (noteKey) idleTimer = setTimeout(() => void relock(), 5 * 60_000);
	}
	function forgetPlain() {
		for (const url of blobs.splice(0)) URL.revokeObjectURL(url);
		editor = null;
		partEditor = undefined;
		writingPart = null;
		docOffset = 0;
		inlineField = null;
		taskValue = taskAdded = '';
		taskForm = null;
		objectMenu = null;
		noteKey = null;
		clearTimeout(idleTimer);
		draft = '';
		savedPlain = '';
		unanswered = [];
		resetHistory();
		textView = null;
		versions = null;
		editing = false;
		sourceMode = false;
	}
	/** "Jetzt sperren", leaving the note, 5 minutes without input. */
	async function relock() {
		const id = note?.id;
		const key = noteKey;
		const user = lockUser();
		if (!id || !key) return;
		if (dirty || pendingWrite) await flush('explicit');
		while (note?.id === id && noteKey === key && lockUser() === user) {
			if (dirty) {
				const text = draft;
				const rev = note.rev;
				try {
					const envelope = await encryptText(key, id, text);
					if (
						draft !== text ||
						note?.id !== id ||
						note.rev !== rev ||
						noteKey !== key ||
						lockUser() !== user
					)
						continue;
					if (dirty) {
						const stored = keepLockedDraft(user, id, {
							rev,
							conflict: saveState === 'conflict',
							envelope,
						});
						notice = t(stored ? 'notes.lock.draftTab' : 'notes.lock.draftMemory');
					}
				} catch {
					notice = t('notes.lock.draftFailed');
					touchIdle();
					return;
				}
			}
			forgetPlain();
			saveState = 'saved';
			return;
		}
	}
	const plainTitle = (text: string) =>
		(text.split('\n').find((l) => l.trim()) ?? '').replace(/^[#\s>*+-]*(\[[ xX]\]\s*)?/, '').trim();

	type UnlockState = {
		purpose: 'open' | 'lock' | 'manage';
		ring: Keyring;
		pepper: string;
		pin: string;
		password: string;
		recovery: string;
		showRecovery: boolean;
		error: string;
		busy: boolean;
	};
	let unlockDlg = $state<UnlockState | null>(null);
	type SetupState = {
		key: Uint8Array<ArrayBuffer>;
		pepper: string;
		pin: string;
		pin2: string;
		usePassword: boolean;
		password: string;
		password2: string;
		passkey: { id: string; output: ArrayBuffer; salt: Uint8Array<ArrayBuffer> } | null;
		passkeyNote: string;
		recovery: string;
		step: 'choose' | 'recovery';
		stored: boolean;
		error: string;
		busy: boolean;
		then: ((key: Uint8Array<ArrayBuffer>) => Promise<void>) | null;
	};
	let setupDlg = $state<SetupState | null>(null);
	const has = (ring: Keyring | undefined, kind: WrapKind) =>
		!!ring?.wraps.some((w) => w.kind === kind);

	async function askKey(purpose: UnlockState['purpose']) {
		const { keyring, pepper } = await loadKeyring();
		if (!keyring) return null;
		unlockDlg = {
			purpose,
			ring: keyring,
			pepper,
			pin: '',
			password: '',
			recovery: '',
			showRecovery: false,
			error: '',
			busy: false,
		};
		return keyring;
	}
	async function tryUnlock(kind: WrapKind) {
		const d = unlockDlg;
		if (!d) return;
		d.busy = true;
		d.error = '';
		let key: Uint8Array<ArrayBuffer> | null = null;
		try {
			for (const w of d.ring.wraps.filter((x) => x.kind === kind)) {
				if (kind === 'passkey') {
					const r = await passkeyPRF(unb64(w.prf ?? ''), w.cred);
					if (!r) {
						d.error = t('notes.lock.passkeyNo');
						continue;
					}
					key = await unwrapKey(w, r.output, d.pepper);
				} else {
					const secret = kind === 'pin' ? d.pin : kind === 'password' ? d.password : d.recovery;
					key = await unwrapKey(w, secret, d.pepper);
				}
				if (key) break;
			}
		} catch {
			key = null;
		}
		d.busy = false;
		// Cancelled meanwhile: the key opens or locks nothing.
		if (unlockDlg !== d) return;
		if (!key) {
			if (!d.error)
				d.error = t(
					kind === 'password' && has(d.ring, 'pin')
						? 'notes.lock.wrongPassword'
						: 'notes.lock.wrong',
				);
			return;
		}
		const purpose = d.purpose;
		unlockDlg = null;
		if (purpose === 'open') await openWith(key);
		else if (purpose === 'lock') await doLock(key);
		else openSetup(key, d.pepper, null);
	}
	async function openWith(key: Uint8Array<ArrayBuffer>) {
		const n = note;
		if (!n?.text) return;
		const user = lockUser();
		const backup = readLockedDraft(user, n.id);
		const plain = await decryptText(key, n.id, n.text);
		const recovered = backup ? await decryptText(key, n.id, backup.envelope) : null;
		if (note?.id !== n.id || lockUser() !== user) return;
		if (plain === null || (backup && recovered === null)) {
			notice = t('notes.lock.damaged');
			return;
		}
		noteKey = key;
		draft = recovered ?? plain;
		savedPlain = plain;
		if (backup && recovered !== plain) {
			manualDraft = true;
			saveState = backup.conflict || backup.rev !== n.rev ? 'conflict' : 'dirty';
			notice = t('notes.lock.draftRecovered');
		} else if (backup) clearLockedDraft(user, n.id);
		resetHistory();
		touchIdle();
	}
	async function unlockOpen() {
		if (!lockPossible()) {
			notice = t('notes.lock.https');
			return;
		}
		try {
			if (!(await askKey('open'))) notice = t('notes.lock.noKeyring');
		} catch (err) {
			notice = err instanceof ApiError ? apiErrorText(err) : t('notes.lock.unreadable');
		}
	}
	/** The lock button: lock this note (set up the lock the first time). */
	async function lockCurrent() {
		moreOpen = false;
		if (!note || note.sharedBy) return;
		if (noteKey) return void relock();
		if (!lockPossible()) {
			notice = t('notes.lock.https');
			return;
		}
		if ((note.shares ?? 0) > 0) {
			notice = t('notes.lock.shared');
			return;
		}
		try {
			const { keyring, pepper } = await loadKeyring();
			if (keyring) await askKey('lock');
			else openSetup(newNoteKey(), pepper, doLock);
		} catch (err) {
			notice = err instanceof ApiError ? apiErrorText(err) : t('notes.lock.unreadable');
		}
	}
	function openSetup(key: Uint8Array<ArrayBuffer>, pepper: string, then: SetupState['then']) {
		setupDlg = {
			key,
			pepper,
			pin: '',
			pin2: '',
			usePassword: false,
			password: '',
			password2: '',
			passkey: null,
			passkeyNote: '',
			recovery: newRecoveryKey(),
			step: 'choose',
			stored: false,
			error: '',
			busy: false,
			then,
		};
	}
	async function setupPasskey() {
		const d = setupDlg;
		if (!d) return;
		d.passkeyNote = '';
		try {
			const salt = newPrfSalt();
			const r = await passkeyPRF(salt);
			if (!r) d.passkeyNote = t('notes.lock.passkeyNo');
			else d.passkey = { ...r, salt };
		} catch {
			d.passkeyNote = t('notes.lock.passkeyNo');
		}
	}
	async function setupNext() {
		const d = setupDlg;
		if (!d) return;
		d.error = '';
		const pinOK = !d.pin || /^\d{4,12}$/.test(d.pin);
		if (!pinOK) return void (d.error = t('notes.lock.pinRule'));
		if (d.pin && d.pin !== d.pin2) return void (d.error = t('notes.lock.pinTwice'));
		if (d.usePassword && !d.password) return void (d.error = t('notes.lock.passwordNeeded'));
		if (d.usePassword && d.password !== d.password2)
			return void (d.error = t('notes.lock.passwordTwice'));
		if (!d.pin && !(d.usePassword && d.password) && !d.passkey)
			return void (d.error = t('notes.lock.oneWay'));
		d.step = 'recovery';
	}
	async function setupFinish() {
		const d = setupDlg;
		if (!d || !d.stored) return;
		d.busy = true;
		try {
			d.pepper = await ensurePepper(d.pepper);
			if ((d.pin || d.usePassword) && !d.pepper) throw new Error(t('notes.lock.pepper'));
			const wraps: Wrap[] = [];
			if (d.pin) wraps.push(await wrapKey(d.key, 'pin', d.pin, d.pepper));
			if (d.usePassword && d.password)
				wraps.push(await wrapKey(d.key, 'password', d.password, d.pepper));
			if (d.passkey)
				wraps.push(
					await wrapKey(d.key, 'passkey', d.passkey.output, d.pepper, {
						cred: d.passkey.id,
						prf: b64(d.passkey.salt),
					}),
				);
			wraps.push(await wrapKey(d.key, 'recovery', d.recovery, d.pepper));
			await saveKeyring({ v: 1, kid: await keyID(d.key), wraps });
			const then = d.then;
			const key = d.key;
			setupDlg = null;
			if (then) await then(key);
			else notice = t('notes.lock.saved');
		} catch (err) {
			d.error =
				err instanceof ApiError && err.code === 'notes_conflict'
					? t('notes.lock.otherDevice')
					: err instanceof ApiError
						? apiErrorText(err)
						: String((err as Error)?.message ?? err);
		} finally {
			if (setupDlg) setupDlg.busy = false;
		}
	}
	/** Locking or unlocking the open note begins, after a save on its way; `end` lets saves go on. */
	async function startLocking(): Promise<{ n: Note; end: () => void } | null> {
		const id = note?.id;
		while (pendingWrite) await pendingWrite;
		const n = note;
		if (!n || n.id !== id || locking) return null;
		let open = () => {};
		locking = { id: n.id, done: new Promise((done) => (open = done)) };
		busy = true;
		return {
			n,
			end: () => {
				locking = null;
				busy = false;
				open();
			},
		};
	}
	/** The note's new form arrived with `text`; what was typed meanwhile stays, unsaved. */
	function lockingDone(text: string, now: string) {
		draft = prevDraft = now;
		savedPlain = text;
		saveFailed = false;
		retries = 0;
		unanswered = [];
		saveState = now === text ? 'saved' : 'dirty';
	}
	/** Encrypts the note (attachments first: new encrypted copies, then the text). */
	async function doLock(key: Uint8Array<ArrayBuffer>) {
		const at = await startLocking();
		if (!at) return;
		const { n } = at;
		try {
			let text = draft;
			const renamed: [string, string][] = [];
			const kept: Attachment[] = [];
			for (const a of n.attachments) {
				if (a.encrypted) continue;
				const blob = await encryptBytes(key, n.id, await attachmentBytes(n.id, a.id));
				const na = await attachEncrypted(n.id, a.name, blob);
				kept.push(na);
				text = remapNoteAttachment(text, a.id, na.id);
				renamed.push([a.id, na.id]);
			}
			const env = await encryptText(key, n.id, text);
			const saved = await lockNote(n.id, env, n.rev, plainTitle(text));
			patchList(saved);
			// Another note was opened meanwhile: it stays as it is.
			if (note?.id !== n.id) return;
			note = { ...saved, text: env };
			noteKey = key;
			lockingDone(
				text,
				renamed.reduce((all, [a, b]) => remapNoteAttachment(all, a, b), draft),
			);
			resetHistory();
			touchIdle();
		} catch (err) {
			notice = apiErrorText(err);
		} finally {
			at.end();
		}
	}
	/** "Sperre entfernen": the plain attachments first, then the plain text. */
	async function removeLock() {
		moreOpen = false;
		const key = noteKey;
		const at = key && (await startLocking());
		if (!at) return;
		const { n } = at;
		try {
			if (noteKey !== key) return;
			let text = draft;
			const renamed: [string, string][] = [];
			for (const a of n.attachments) {
				if (!a.encrypted) continue;
				const plain = await decryptBytes(key, n.id, await attachmentBytes(n.id, a.id));
				if (!plain) throw new Error(t('notes.lock.damaged'));
				const na = await attach(n.id, new File([plain], a.name), true);
				text = remapNoteAttachment(text, a.id, na.id);
				renamed.push([a.id, na.id]);
			}
			const saved = await unlockNote(n.id, text, n.rev);
			clearLockedDraft(lockUser(), n.id);
			patchList(saved);
			if (note?.id !== n.id) return;
			// Locked again by the clock meanwhile: the editor is empty, nothing was typed.
			const now =
				noteKey === key
					? renamed.reduce((all, [a, b]) => remapNoteAttachment(all, a, b), draft)
					: text;
			noteKey = null;
			clearTimeout(idleTimer);
			note = { ...saved, text };
			lockingDone(text, now);
		} catch (err) {
			notice = err instanceof Error && !(err instanceof ApiError) ? err.message : apiErrorText(err);
		} finally {
			at.end();
		}
	}
	/** Pictures and files of a locked note: fetched, decrypted, shown as blob URLs. */
	const blobs: string[] = [];
	function lockedImages(el: HTMLElement, _html: string) {
		const fill = () => {
			const n = note;
			const key = noteKey;
			if (!n?.locked || !key) return;
			for (const img of el.querySelectorAll<HTMLImageElement>('img')) {
				const m = /\/attachments\/([0-9a-f]{16})/.exec(img.getAttribute('src') ?? '');
				if (!m || img.dataset.dec) continue;
				img.dataset.dec = '1';
				img.removeAttribute('src');
				void attachmentBytes(n.id, m[1])
					.then((data) => decryptBytes(key, n.id, data))
					.then((plain) => {
						if (!plain || note?.id !== n.id || noteKey !== key || !img.isConnected) return;
						const url = URL.createObjectURL(new Blob([plain]));
						blobs.push(url);
						img.src = url;
					})
					.catch(() => {});
			}
		};
		fill();
		return { update: () => void tick().then(fill) };
	}
	onDestroy(() => {
		for (const u of blobs) URL.revokeObjectURL(u);
		clearTimeout(idleTimer);
	});
	async function loadPdf(id: string): Promise<ArrayBuffer> {
		const n = note,
			key = noteKey;
		const att = n?.attachments?.find(
			(a) => a.id === id && (a.type === 'application/pdf' || a.name.toLowerCase().endsWith('.pdf')),
		);
		if (!n || !att || (n.locked && !key)) throw new Error('Unavailable');
		const bytes = await attachmentBytes(n.id, att.id);
		const clear = att.encrypted && key ? await decryptBytes(key, n.id, bytes) : bytes;
		if (!clear || note?.id !== n.id || (n.locked && noteKey !== key))
			throw new Error('Unavailable');
		return clear;
	}
	async function downloadEncrypted(a: Attachment) {
		const n = note;
		const key = noteKey;
		if (!n || !key) return;
		try {
			const plain = await decryptBytes(key, n.id, await attachmentBytes(n.id, a.id));
			if (plain) saveBlob(new Blob([plain]), a.name, window.frameElement?.ownerDocument);
		} catch (err) {
			notice = apiErrorText(err);
		}
	}
	async function manageLock() {
		if (!lockPossible()) {
			notice = t('notes.lock.https');
			return;
		}
		try {
			const ring = await askKey('manage');
			if (!ring) {
				const { pepper } = await loadKeyring();
				openSetup(newNoteKey(), pepper, null);
			}
		} catch (err) {
			notice = err instanceof ApiError ? apiErrorText(err) : t('notes.lock.unreadable');
		}
	}
	const TEXT_EXT = /\.(ya?ml|json|txt|md|log|conf|cfg|ini|toml|sh|py|js|ts|go|sql|csv|xml|env)$/i;
	const textLang: Record<string, string> = {
		yml: 'yaml',
		yaml: 'yaml',
		json: 'json',
		sh: 'shell',
		py: 'python',
		js: 'javascript',
		ts: 'javascript',
		go: 'go',
		sql: 'sql',
		ini: 'ini',
		conf: 'ini',
		cfg: 'ini',
		toml: 'ini',
	};
	let textView = $state<{ name: string; html: string; lang: string; error: string } | null>(null);
	async function viewText(noteID: string, att: { id: string; name: string }) {
		textView = { name: att.name, html: '', lang: '', error: '' };
		const key = noteKey;
		try {
			let body: string;
			if (note?.locked && key) {
				const plain = await decryptBytes(key, noteID, await attachmentBytes(noteID, att.id));
				if (!plain) throw new Error('damaged');
				body = new TextDecoder().decode(plain);
			} else {
				const res = await fetch(attachmentURL(noteID, att.id, true), {
					credentials: 'same-origin',
				});
				if (!res.ok) throw new Error(String(res.status));
				body = await res.text();
			}
			const ext = (att.name.split('.').pop() ?? '').toLowerCase();
			const lang = textLang[ext] ?? guessLanguage(body);
			// Left or locked meanwhile: its text does not come back.
			if (note?.id !== noteID || noteKey !== key) return;
			textView = { name: att.name, html: highlight(body, lang), lang, error: '' };
		} catch {
			if (note?.id !== noteID || noteKey !== key) return;
			textView = { name: att.name, html: '', lang: '', error: t('notes.file.error') };
		}
	}
	function downloadMarkdown(n: Note) {
		moreOpen = false;
		const name =
			(titleOf(n)
				.replace(/[\\/:*?"<>|]+/g, '-')
				.trim() || 'Notiz') + '.md';
		saveBlob(
			new Blob([draft], { type: 'text/markdown;charset=utf-8' }),
			name,
			window.frameElement?.ownerDocument,
		);
	}
	async function printNote() {
		moreOpen = false;
		if (editing) await toggleEdit();
		await tick();
		window.print();
	}
	let importing = $state(false);
	let imported = $state('');
	async function importFile(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		importing = true;
		imported = '';
		try {
			const r = await importNotes(file);
			imported = t('notes.import.done', {
				notes: r.notes,
				folders: r.folders,
				files: r.attachments,
			});
			if (r.skipped?.length) imported += ' ' + t('notes.import.skipped', { n: r.skipped.length });
			await reload();
			pick({ kind: 'folder', id: r.folder });
		} catch (err) {
			imported = apiErrorText(err);
		} finally {
			importing = false;
		}
	}
	const headings = $derived(note && !editing ? headingsOf(draft) : []);
	function sorted(list: Note[]): Note[] {
		const out = [...list];
		if (sortBy === 'title') out.sort((a, b) => titleOf(a).localeCompare(titleOf(b)));
		else if (sortBy === 'created') out.sort((a, b) => b.created.localeCompare(a.created));
		return out;
	}
	const listed = $derived.by((): Note[] => {
		if (place.kind === 'trash') return trash?.notes ?? [];
		const all = view?.notes ?? [];
		if (place.kind === 'filter') {
			const q = place.query;
			return all.filter((n) => matchesFilter(n, q));
		}
		if (place.kind === 'tag') {
			const tag = place.tag;
			return all.filter((n) => n.tags?.includes(tag));
		}
		if (place.kind === 'shared') return all.filter((n) => n.sharedBy && !n.folder);
		if (place.kind === 'folder') {
			const inside = belowOf(folders, place.id);
			const extra = new Set(
				shortcuts.flatMap((e) => (e.kind === 'location' && inside.has(e.folder) ? [e.note] : [])),
			);
			return all.filter((n) => (n.folder && inside.has(n.folder)) || extra.has(n.id));
		}
		return all;
	});
	const pinned = $derived(place.kind === 'trash' ? [] : sorted(listed.filter((n) => n.pinned)));
	const rest = $derived(place.kind === 'trash' ? listed : sorted(listed.filter((n) => !n.pinned)));
	const heading = $derived(
		place.kind === 'filter'
			? place.query
			: place.kind === 'shared'
				? t('notes.side.shared')
				: place.kind === 'trash'
					? t('notes.side.trash')
					: place.kind === 'tag'
						? '#' + place.tag
						: current
							? current.name
							: t('notes.side.all'),
	);
	$effect(() => {
		pagePath.value = inWindow ? [{ label: heading }] : [];
		return () => {
			pagePath.value = [];
		};
	});
	/** Where "Neue Notiz" puts a note: the open folder when the account may write there. */
	const newIn = $derived(current && !current.readOnly ? current.id : '');
	const canNew = $derived(
		place.kind !== 'shared' && place.kind !== 'trash' && !(current && current.readOnly),
	);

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
	let retries = 0;
	let gone = false;
	onDestroy(() => {
		gone = true;
		clearTimeout(timer);
		// After a failure the page asked: what was discarded there is not saved here.
		if (!saveFailed) void flush();
	});
	/** "Automatisch speichern" after a failure: again in 5 s, 10 s, 20 s … at most 5 minutes. */
	function retryLater() {
		if (gone || !autosave) return;
		const id = note?.id;
		clearTimeout(timer);
		timer = setTimeout(
			() => {
				if (!autosave || saveState !== 'error' || note?.id !== id) return;
				// Asked right now whether to keep the text: the answer decides.
				if (askSave) retryLater();
				else void flush('explicit');
			},
			Math.min(5000 * 2 ** retries++, 5 * 60_000),
		);
	}

	async function open(id: string, reloadCurrent = false) {
		if (!reloadCurrent && id === selected && note?.id === id) {
			if (compact) level = 'content';
			return;
		}
		if (id !== selected && !(await leaveNote())) return;
		formatSelection = null;
		// 1.95: reading the same note again (after Kyce changed it) keeps Kyce's field.
		if (!(reloadCurrent && id === selected)) closeAgent();
		taskForm = null;
		objectMenu = null;
		manualDraft = false;
		if (noteKey) forgetPlain();
		pasted = null;
		moreOpen = false;
		selected = id;
		note = null;
		noteError = '';
		writingPart = null;
		editor = null;
		partEditor = undefined;
		docOffset = 0;
		inlineField = null;
		editing = false;
		sourceMode = false;
		saveState = 'saved';
		saveFailed = false;
		retries = 0;
		unanswered = [];
		if (compact) level = 'content';
		try {
			const n = await getNote(id);
			if (selected !== id) return;
			note = n;
			rememberNote(n.id);
			// A locked note opens sealed: its envelope never goes into the editor.
			draft = n.locked ? '' : (n.text ?? '');
			savedPlain = draft;
			resetHistory();
			backlinks = [];
			if (!n.trashed)
				void loadBacklinks(id)
					.then((list) => {
						if (selected === id) backlinks = list;
					})
					.catch(() => {});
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

	/** After typing (snap: the text before goes onto the undo stack). */
	function typed(snap = true) {
		manualDraft = !autosave;
		if (!note || note.readOnly) return;
		touchIdle();
		if (snap && prevDraft !== draft) snapshot(prevDraft);
		prevDraft = draft;
		if (saveState === 'conflict') return;
		saveState = 'dirty';
		retries = 0;
		clearTimeout(timer);
		if (autosave) timer = setTimeout(() => void flush(), 700);
	}

	/** Serialise revisions. A queued checklist change must never commit a newer manual text draft. */
	async function flush(mode: 'auto' | 'explicit' | 'task' = 'auto') {
		const id = note?.id;
		while (pendingWrite || locking?.id === id)
			await (locking?.id === id ? locking?.done : pendingWrite);
		if (note?.id !== id) return;
		if (!note || (saveState !== 'dirty' && !(mode !== 'auto' && saveState === 'error'))) return;
		if (!autosave && (mode === 'auto' || (mode === 'task' && manualDraft))) return;
		clearTimeout(timer);
		const write = writeDraft(note, draft);
		pendingWrite = write;
		try {
			await write;
		} finally {
			if (pendingWrite === write) pendingWrite = null;
		}
	}
	/** Texts sent since the last success: one may have arrived although no answer came. */
	let unanswered: string[] = [];
	/** After a conflict: the note as it is on the NAS if this page wrote it so itself, else null. */
	async function ownWrite(n: Note, key: typeof noteKey, sent: string[]) {
		const fresh = await getNote(n.id);
		if (!!fresh.locked !== !!n.locked || fresh.text === undefined) return null;
		const text = n.locked ? key && (await decryptText(key, n.id, fresh.text)) : fresh.text;
		return typeof text === 'string' && sent.includes(text) ? { fresh, text } : null;
	}
	/** The NAS has `text` of the open note, as `saved`. */
	function stored(saved: Note, text: string) {
		saveFailed = false;
		retries = 0;
		unanswered = [];
		savedPlain = text;
		if (draft === text) {
			manualDraft = false;
			if (saved.locked) clearLockedDraft(lockUser(), saved.id);
		}
		note = saved;
		saveState = draft === text ? 'saved' : 'dirty';
		if (saveState === 'dirty' && autosave) typed(false);
		patchList(saved);
	}
	async function writeDraft(n: Note, text: string): Promise<void> {
		if (n.locked && !noteKey) return;
		const key = noteKey;
		saveState = 'saving';
		try {
			// 1.62: a locked note goes to the NAS only encrypted.
			const body = n.locked && key ? await encryptText(key, n.id, text) : text;
			const saved = n.locked
				? await saveLockedNote(n.id, body, n.rev, plainTitle(text))
				: await saveNote(n.id, text, n.rev);
			if (note?.id === n.id) stored({ ...saved, text: body }, text);
			else patchList(saved);
		} catch (err) {
			if (note?.id !== n.id) return;
			saveFailed = true;
			let failure = err;
			if (err instanceof ApiError && err.code === 'notes_conflict') {
				let own: Awaited<ReturnType<typeof ownWrite>> = null;
				try {
					// Only the answer of an earlier save was lost? Then the NAS has that very text.
					if (unanswered.length) own = await ownWrite(n, key, unanswered);
					failure = null;
				} catch (unread) {
					// Not known yet: the next try asks again.
					failure = unread;
				}
				if (note?.id !== n.id) return;
				if (own) {
					note = own.fresh;
					if (own.text !== text) return writeDraft(own.fresh, text);
					return stored(own.fresh, text);
				}
				if (!failure) {
					saveState = 'conflict';
					return;
				}
			} else if (
				!(err instanceof ApiError && err.code === 'nas_unreachable') &&
				!unanswered.includes(text)
			)
				unanswered.push(text);
			saveState = 'error';
			saveError = apiErrorText(failure);
			retryLater();
		}
	}

	async function reloadNote() {
		if (!note) return;
		const id = note.id;
		const user = lockUser();
		const locked = note.locked;
		saveState = 'saved';
		await open(id, true);
		if (locked && note?.id === id && !noteError) clearLockedDraft(user, id);
	}

	let tplOpen = $state(false);
	const BUILTIN = ['meeting', 'shopping', 'project', 'diary', 'checklist'] as const;
	function fillTemplate(text: string): string {
		const now = new Date();
		return text
			.replaceAll('{date}', now.toLocaleDateString(document.documentElement.lang || undefined))
			.replaceAll(
				'{time}',
				now.toLocaleTimeString(document.documentElement.lang || undefined, {
					hour: '2-digit',
					minute: '2-digit',
				}),
			);
	}
	let creating = $state(false);
	function fromTemplate(kind: string) {
		tplOpen = false;
		return newNote('', kind !== 'checklist' && kind !== 'shopping', kind);
	}
	async function newNote(start = '', write = true, template?: string) {
		if (creating || busy) return;
		creating = true;
		busy = true;
		notice = '';
		const folder = newIn;
		const origin = selected;
		try {
			if (!(await leaveNote())) return;
			let text = start || (place.kind === 'tag' ? '\n\n#' + place.tag : '');
			if (template) {
				const source = BUILTIN.includes(template as (typeof BUILTIN)[number])
					? t(('notes.tpl.' + template + '.text') as MessageKey)
					: ((await getNote(template)).text ?? '');
				text = fillTemplate(source);
			}
			const n = await createNote(folder, text);
			patchList(n);
			if (selected !== origin) return;
			query = '';
			hits = null;
			await open(n.id);
			if (note?.id !== n.id) return;
			creating = false;
			editing = write;
			await tick();
			if (write && structured) await writePiece(pieces.findIndex((p) => p.kind === 'text'));
			else if (write) editor?.focus();
		} catch (err) {
			notice = apiErrorText(err);
		} finally {
			creating = false;
			busy = false;
		}
	}

	async function toggleEdit() {
		if (editing) {
			if (autosave) await flush();
			writingPart = null;
			editor = null;
			editing = false;
			sourceMode = false;
		} else {
			editing = true;
			if (structured && !sourceMode) {
				await writePiece(pieces.findIndex((p) => p.kind === 'text'));
				return;
			}
			await tick();
			editor?.focus();
		}
	}

	/** A click on a checkbox of the shown note ticks its line and saves. */
	async function clickedNote(e: MouseEvent) {
		const target = e.target as HTMLElement | null;
		const wiki = target?.closest?.('a.n-wiki') as HTMLElement | null;
		const tagLink = target?.closest?.('a.n-tag') as HTMLElement | null;
		if (wiki || tagLink) {
			e.preventDefault();
			if (tagLink?.dataset.tag) pick({ kind: 'tag', tag: tagLink.dataset.tag });
			else if (wiki?.dataset.wiki) await followLink(wiki.dataset.wiki);
			return;
		}
		if (target?.closest?.('[data-tool], [data-doc-field], [data-block-writing], [data-doc-table]'))
			return;
		const task = target?.closest<HTMLElement>('li.n-task');
		if (task && !target?.closest('a') && note && !note.readOnly && !note.trashed) {
			if (window.getSelection()?.toString()) return;
			if (target?.closest('.task-more')) {
				menuButton(e, task);
				return;
			}
			const range = taskRange(task)!;
			if (!taskText(draft.split('\n')[range.start]).trim()) {
				editTask(range, 'edit');
				return;
			}
			taskChanged(toggleLine(draft, range.start));
			return;
		}
		if (task) return;
		const part = target?.closest<HTMLElement>('[data-note-part]');
		if (
			part &&
			structured &&
			!target?.closest('a,button,textarea') &&
			!window.getSelection()?.toString()
		) {
			await writePiece(Number(part.dataset.notePart));
			return;
		}
		if (structured) return;
		// 1.58 (owner: "wenn ich in das Feld tippe zum Bearbeiten, dass ich da
		// dann direkt schreiben kann"): on the phone a tap on the text writes.
		if (
			compact &&
			note &&
			!note.trashed &&
			!note.readOnly &&
			!target?.closest?.('a, button, summary')
		) {
			if (!window.getSelection()?.toString()) {
				await ensureEditing();
				editor?.focus();
			}
			return;
		}
	}

	function insertAt(text: string, lineStart = false) {
		if (!note || note.readOnly) return;
		const el = editor;
		const at = editing ? caret().start : draft.length;
		let pos = at;
		if (lineStart) pos = draft.lastIndexOf('\n', at - 1) + 1;
		const before = draft.slice(0, pos);
		const lead = !lineStart && before && !before.endsWith('\n') ? '\n' : '';
		snapshot(draft, true);
		draft = before + lead + text + draft.slice(pos);
		prevDraft = draft;
		lastSnap = 0;
		typed(false);
		if (el && editing) {
			const next = pos + lead.length + text.length;
			place2({ start: next, end: next });
		}
	}

	async function ensureEditing() {
		if (!editing) await toggleEdit();
		await tick();
		return editor;
	}
	async function addChecklist() {
		if (!editing) {
			appendTask();
			return;
		}
		const el = await ensureEditing();
		if (el || structured) applyEdit(lineEdit(draft, caret().start, caret().end, '- [ ] '));
	}
	async function addCode() {
		const el = await ensureEditing();
		if (el || structured) applyEdit(codeEdit(draft, caret().start, caret().end));
	}
	async function addHeading() {
		const el = await ensureEditing();
		if (el || structured) applyEdit(lineEdit(draft, caret().start, caret().end, '# '));
	}
	async function addBold() {
		const el = await ensureEditing();
		if (el || structured) applyEdit(wrapEdit(draft, caret().start, caret().end, '**'));
	}

	let askCreate = $state('');
	/** [[Titel]]: the note of that title, or the question to make it. */
	async function followLink(title: string) {
		const want = title.trim().toLowerCase();
		const hit = (view?.notes ?? []).find((n) => n.title.trim().toLowerCase() === want);
		if (hit) await open(hit.id);
		else askCreate = title.trim();
	}
	async function createLinked() {
		const title = askCreate;
		askCreate = '';
		if (title) await newNote('# ' + title + '\n');
	}

	/** On the phone the note reaches the bottom of the screen (the toolbar sits there). */
	function fillDown(el: HTMLElement, on: boolean) {
		let active = on;
		const set = () => {
			if (!active) return el.style.removeProperty('--fill');
			const top = el.getBoundingClientRect().top + window.scrollY;
			const viewport = window.visualViewport;
			const inset =
				viewport && viewport.scale === 1
					? Math.max(0, window.innerHeight - viewport.height - viewport.offsetTop)
					: 0;
			el.style.setProperty('--keyboard-inset', inset + 'px');
			el.style.setProperty(
				'--fill',
				`calc(100dvh - ${Math.max(0, Math.round(top))}px - var(--notes-bottom,0px))`,
			);
		};
		set();
		window.addEventListener('resize', set);
		window.visualViewport?.addEventListener('resize', set);
		window.visualViewport?.addEventListener('scroll', set);
		return {
			update(next: boolean) {
				active = next;
				set();
			},
			destroy() {
				window.removeEventListener('resize', set);
				window.visualViewport?.removeEventListener('resize', set);
				window.visualViewport?.removeEventListener('scroll', set);
			},
		};
	}

	// ---- keys, paste, drop ----
	function keyed(e: KeyboardEvent) {
		const mod = e.ctrlKey || e.metaKey;
		const key = e.key.toLowerCase();
		if (mod && !e.altKey && key === 's') {
			e.preventDefault();
			void flush('explicit');
		} else if (mod && !e.altKey && key === 'z') {
			e.preventDefault();
			if (e.shiftKey) redo();
			else undo();
		} else if (mod && !e.altKey && key === 'y') {
			e.preventDefault();
			redo();
		} else if (mod && !e.altKey && key === 'b') {
			e.preventDefault();
			void addBold();
		} else if (e.key === 'Enter' && !e.shiftKey && !mod && editor) {
			if (caret().start !== caret().end) return;
			const ed = enterEdit(draft, caret().start);
			if (ed) {
				e.preventDefault();
				applyEdit(ed);
			}
		}
	}
	function pastedIn(e: ClipboardEvent) {
		const files = [...(e.clipboardData?.files ?? [])];
		if (files.length) {
			e.preventDefault();
			void uploadFiles(files);
			return;
		}
		const text = e.clipboardData?.getData('text/plain') ?? '';
		const el = editor;
		if (!text || !el) return;
		const ed = pasteEdit(draft, caret().start, caret().end, text);
		if (!ed) return;
		e.preventDefault();
		applyEdit(ed);
		pasted = { lang: ed.lang };
		clearTimeout(pastedTimer);
		pastedTimer = setTimeout(() => (pasted = null), 8000);
	}
	function undoPaste() {
		pasted = null;
		undo();
	}
	function dropped(e: DragEvent) {
		const files = [...(e.dataTransfer?.files ?? [])];
		if (!files.length || !note || note.readOnly) return;
		e.preventDefault();
		void uploadFiles(files);
	}

	// ---- the context menu (right click; Shift + right click and a finger keep the system's) ----
	function contextMenu(e: MouseEvent, view: boolean) {
		if (e.defaultPrevented || e.shiftKey || (e as PointerEvent).pointerType === 'touch' || !note)
			return;
		e.preventDefault();
		moreOpen = false;
		const x = Math.min(e.clientX, window.innerWidth - 248);
		const y = Math.min(e.clientY, window.innerHeight - 380);
		const surface = view ? readingSurface : (editor ?? inlineField);
		const quote =
			withAgent && !isLocked && !note.trashed && surface ? readSelection(surface)?.text : undefined;
		ctx = { x: Math.max(8, x), y: Math.max(8, y), view, quote };
	}
	const canPaste =
		typeof navigator !== 'undefined' && !!navigator.clipboard?.readText && isSecureContext;
	async function ctxRun(kind: string) {
		const c = ctx;
		ctx = null;
		const el = editor;
		const id = note?.id;
		if (!c) return;
		const sel = c.view
			? (window.getSelection()?.toString() ?? '')
			: el
				? draft.slice(caret().start, caret().end)
				: '';
		try {
			if ((kind === 'copy' || kind === 'cut') && sel) {
				await navigator.clipboard.writeText(sel);
				if (kind === 'cut' && el && note?.id === id)
					applyEdit({
						text: draft.slice(0, caret().start) + draft.slice(caret().end),
						start: caret().start,
						end: caret().start,
					});
			} else if (kind === 'paste' && el) {
				const text = await navigator.clipboard.readText();
				// The browser may ask first: another note can be open by now.
				if (note?.id !== id) return;
				const at = caret().start;
				applyEdit(
					pasteEdit(draft, at, caret().end, text) ?? {
						text: draft.slice(0, at) + text + draft.slice(caret().end),
						start: at + text.length,
						end: at + text.length,
					},
				);
			}
		} catch {
			notice = t('notes.ctx.clipboard');
		}
		if (kind === 'edit') await ensureEditing();
		else if (kind === 'bold') await addBold();
		else if (kind === 'heading') await addHeading();
		else if (kind === 'checklist') await addChecklist();
		else if (kind === 'code') await addCode();
		else if (kind === 'attach') fileInput?.click();
		else if (kind === 'undo') undo();
		else if (kind === 'redo') redo();
	}
	function closeMenus(e: KeyboardEvent) {
		if (
			(e.ctrlKey || e.metaKey) &&
			!e.altKey &&
			!e.shiftKey &&
			!e.isComposing &&
			e.key.toLowerCase() === 'o' &&
			view &&
			!document.querySelector('dialog[open]')
		) {
			e.preventDefault();
			showSwitcher();
		}
		if (e.key === 'Escape' && (ctx || moreOpen)) {
			ctx = null;
			moreOpen = false;
		}
	}

	// ---- versions ----
	async function openVersions() {
		moreOpen = false;
		const id = note?.id;
		if (!id) return;
		versions = { list: null, shown: null, error: '' };
		try {
			const list = await listVersions(id);
			if (versions && note?.id === id) versions = { ...versions, list };
		} catch (err) {
			if (versions && note?.id === id) versions = { ...versions, error: apiErrorText(err) };
		}
	}
	async function showVersion(v: Version) {
		const id = note?.id;
		if (!id || !versions) return;
		try {
			const full = await getVersion(id, v.rev);
			// "Wiederherstellen" writes it into the open note: only its own.
			if (versions && note?.id === id) versions = { ...versions, shown: full };
		} catch (err) {
			if (versions && note?.id === id) versions = { ...versions, error: apiErrorText(err) };
		}
	}
	async function restoreVersion() {
		const v = versions?.shown;
		if (!v || !note) return;
		versions = null;
		snapshot(draft, true);
		draft = v.text ?? '';
		prevDraft = draft;
		saveState = 'dirty';
		await flush('explicit');
	}

	// ---- the note changed elsewhere (the Agent, another device) ----
	async function refresh() {
		if (document.visibilityState === 'hidden') return;
		await reload();
		const n = note;
		if (!n || dirty || saveState === 'saving') return;
		try {
			const fresh = await getNote(n.id);
			if (note?.id === n.id && fresh.rev > note.rev && !dirty && !pendingWrite && !taskForm) {
				if (fresh.locked) {
					const plain = noteKey && fresh.text ? await decryptText(noteKey, n.id, fresh.text) : null;
					note = fresh;
					if (plain !== null) draft = savedPlain = plain;
				} else {
					note = fresh;
					draft = savedPlain = fresh.text ?? '';
				}
				resetHistory();
			}
		} catch {
			// gone or not reachable: the list shows it with the next look
		}
	}
	onMount(() => {
		const every = setInterval(() => void refresh(), 20000);
		const seen = () => void refresh();
		window.addEventListener('focus', seen);
		document.addEventListener('visibilitychange', seen);
		return () => {
			clearInterval(every);
			window.removeEventListener('focus', seen);
			document.removeEventListener('visibilitychange', seen);
		};
	});

	async function upload(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		const files = [...(input.files ?? [])];
		input.value = '';
		await uploadFiles(files);
	}
	async function uploadFiles(files: File[]) {
		if (!note || !files.length || note.readOnly || sealed) return;
		// The note, its lock and its key of this moment: every file goes there,
		// whatever is open by the time an upload is through.
		const { id, locked } = note;
		const key = noteKey;
		const name = titleOf(note);
		if (!editing) {
			editing = true;
			await tick();
		}
		busy = true;
		notice = '';
		const left = [...files];
		const sent: Attachment[] = [];
		// A link goes only into the text it was meant for (not once it was left or locked).
		let linked = true;
		try {
			while (left.length) {
				const file = left[0];
				const a =
					locked && key
						? await attachEncrypted(
								id,
								file.name,
								await encryptBytes(key, id, await file.arrayBuffer()),
							)
						: await attach(id, file);
				left.shift();
				sent.push(a);
				if (note?.id !== id || noteKey !== key) linked = false;
				if (note?.id === id) {
					// Read again meanwhile, the note may name some of them already.
					const known = new Set(note.attachments.map((x) => x.id));
					note.attachments = [...note.attachments, ...sent.filter((x) => !known.has(x.id))];
				}
				if (!linked) continue;
				const image =
					/^image\/(png|jpeg|gif|webp)$/.test(a.type) ||
					(!!a.encrypted && /\.(png|jpe?g|gif|webp)$/i.test(a.name));
				insertAt(`${image ? '!' : ''}[${a.name.replace(/[[\]]/g, '')}](att:${a.id})\n`);
			}
			if (linked) await flush();
			else notice = t('notes.attach.elsewhere', { note: name });
		} catch (err) {
			notice =
				apiErrorText(err) +
				' ' +
				t('notes.attach.missing', { note: name, files: left.map((f) => f.name).join(', ') });
		} finally {
			busy = false;
		}
	}

	async function removeAttachment() {
		const a = askDetach;
		const id = note?.id;
		if (!a || !id) return;
		busy = true;
		try {
			await detach(id, a.id);
			if (note?.id === id) note.attachments = note.attachments.filter((x) => x.id !== a.id);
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
		const id = moveID;
		try {
			const saved = await moveNote(id, folder);
			patchList(saved);
			if (note?.id === id) note = { ...note, folder: saved.folder };
		} catch (err) {
			notice = apiErrorText(err);
		}
	}

	let trashedNote = $state<Note | null>(null);
	/** "Löschen": into the Papierkorb at once, with "Rückgängig" (1.60). */
	async function toTrash(n: Note) {
		if (n.id === note?.id && !(await leaveNote())) return;
		if (n.sharedBy || n.trashed) {
			askDelete = n;
			return;
		}
		busy = true;
		try {
			await deleteNote(n.id);
			trashedNote = n;
			if (selected === n.id) {
				closeSelected();
				if (compact) level = 'list';
			}
			await reload();
		} catch (err) {
			notice = apiErrorText(err);
		} finally {
			busy = false;
		}
	}
	async function restore(n: Note) {
		busy = true;
		try {
			await restoreNote(n.id);
			if (trashedNote?.id === n.id) trashedNote = null;
			if (selected === n.id) await open(n.id, true);
			await reload();
			if (place.kind === 'trash') await loadTrashNow();
		} catch (err) {
			notice = apiErrorText(err);
		} finally {
			busy = false;
		}
	}
	let askEmpty = $state(false);
	async function confirmEmpty() {
		askEmpty = false;
		busy = true;
		try {
			await emptyTrash();
			if (note?.trashed) closeSelected();
			await loadTrashNow();
		} catch (err) {
			notice = apiErrorText(err);
		} finally {
			busy = false;
		}
	}
	async function toggleTemplate(n: Note) {
		moreOpen = false;
		try {
			const saved = await setTemplate(n.id, !n.template);
			patchList(saved);
			if (note?.id === n.id) note = { ...note, template: saved.template };
		} catch (err) {
			notice = apiErrorText(err);
		}
	}
	// The table editor (… › Tabelle): the table at the caret, or a new one.
	let tableDialog = $state<{ table: Table | null; pos: number; rows: string[][] } | null>(null);
	async function openTable() {
		moreOpen = false;
		ctx = null;
		const el = await ensureEditing();
		const pos = caret().start;
		const table = tableAt(draft, pos);
		const head = [1, 2, 3].map((i) => t('notes.table.column', { n: i }));
		tableDialog = {
			table,
			pos,
			rows: table ? table.rows.map((r) => [...r]) : [head, ['', '', ''], ['', '', '']],
		};
	}
	function tableApply() {
		const d = tableDialog;
		tableDialog = null;
		if (d) applyEdit(tableEdit(draft, d.table, d.pos, d.rows));
	}
	async function confirmDelete() {
		const n = askDelete;
		if (!n) return;
		busy = true;
		try {
			await deleteNote(n.id);
			askDelete = null;
			if (place.kind === 'trash') await loadTrashNow();
			if (selected === n.id) {
				closeSelected();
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
		clearTimeout(searchTimer);
		searchCtl?.abort();
		place = p;
		query = '';
		hits = null;
		if (p.kind === 'trash') {
			trashedNote = null;
			void loadTrashNow();
		}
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
		askFolder = null;
		if (note?.folder && belowOf(folders, a.folder.id).has(note.folder) && !(await leaveNote()))
			return;
		busy = true;
		try {
			await deleteFolder(a.folder.id);
			if (note?.folder && belowOf(folders, a.folder.id).has(note.folder)) {
				closeSelected();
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
		askLeave = null;
		const grant = a.id.split('.')[0];
		if (note?.id.split('.')[0] === grant && !(await leaveNote())) return;
		busy = true;
		try {
			await leaveShared(grant);
			if (note?.id.split('.')[0] === grant) closeSelected();
			place = { kind: 'all' };
			await reload();
		} catch (err) {
			notice = apiErrorText(err);
			askLeave = null;
		} finally {
			busy = false;
		}
	}

	const rendered = $derived(
		note
			? renderedNote(
					draft,
					note.id,
					!!note.readOnly || !!note.trashed,
					{
						open: t('notes.check.open'),
						done: t('notes.check.done'),
						code: t('notes.code.recognised'),
						empty: t('notes.task.empty'),
						actions: t('notes.task.actions'),
					},
					true,
				)
			: { html: '', total: 0, done: 0, blocks: [] as BlockRange[], objects: [], headingLines: [] },
	);
	const shownHtml = $derived(rendered.html);
	const structured = $derived(rendered.blocks.length > 0 || rendered.objects.length > 0);
	const pieces = $derived(documentPieces(draft, rendered.objects, rendered.blocks));
	let writingPart = $state<{ id: string; index: number } | null>(null);
	function pieceHtml(p: Piece) {
		const offset = rendered.headingLines.filter((line) => line < p.from).length;
		return renderedNote(p.value, note?.id ?? '', true, {
			open: t('notes.check.open'),
			done: t('notes.check.done'),
			code: t('notes.code.recognised'),
		}).html.replace(/(<h[1-6] id="n-h-)(\d+)"/g, (_, tag, n) => tag + (Number(n) + offset) + '"');
	}
	async function writePiece(index: number, selection?: { start: number; end: number }) {
		if (!note || note.readOnly || note.trashed || sealed || saveState === 'conflict') return;
		const piece = pieces[index];
		if (piece?.kind !== 'text') return;
		editing = true;
		sourceMode = false;
		writingPart = { id: note.id, index };
		await tick();
		const field = document.querySelector<HTMLTextAreaElement>(
			'[data-note-part="' + index + '"] textarea',
		);
		if (field) {
			editor = field;
			field.focus();
			const start = selection ? selection.start - piece.start : field.value.length;
			field.setSelectionRange(start, selection ? selection.end - piece.start : start);
			grow();
		}
	}
	function changePiece(p: Piece, value: string) {
		if (!note || note.readOnly || note.trashed || sealed || saveState === 'conflict') return;
		const next = draft.slice(0, p.start) + p.prefix + value + p.suffix + draft.slice(p.end);
		if (next === draft) return;
		draft = next;
		typed();
	}
	function nextTask(p: Piece) {
		if (!note || note.readOnly || note.trashed || sealed || saveState === 'conflict') return;
		const line = p.value.replace(/(\[[ xX]\]).*$/, '[ ] ');
		const end = p.itemEnd ?? p.to;
		const lines = draft.split('\n');
		let insert = end;
		while (insert > p.to && !lines[insert - 1]?.trim()) insert--;
		if (!/^\s*(?:[-*+]|\d+[.)])\s+\[ \]\s*$/.test(lines[insert] ?? '')) {
			lines.splice(insert, 0, line);
			draft = lines.join('\n');
			typed();
		}
		void tick().then(() =>
			document
				.querySelector<HTMLElement>('[data-doc-line="' + insert + '"] [data-doc-task]')
				?.focus(),
		);
	}
	function addTool(kind: NoteBlock['kind']) {
		moreOpen = false;
		if (!note || note.readOnly || note.trashed || sealed || saveState === 'conflict') return;
		const caretAt = editing ? caret().start : draft.length;
		const object =
			structured && !sourceMode
				? pieces.find((p) => p.kind !== 'text' && caretAt >= p.start && caretAt <= p.end)
				: null;
		const at = object?.end ?? caretAt;
		const insert = asFence(newBlock(kind));
		const start = draft.slice(0, at),
			end = draft.slice(at);
		const before = start && !start.endsWith('\n') ? '\n' : '';
		const after = end.startsWith('\n') ? '' : '\n';
		taskChanged(start + before + insert + after + end);
		editing = false;
		sourceMode = false;
		writingPart = null;
		const line = start.split('\n').length - 1 + (before ? 1 : 0);
		void tick().then(() =>
			document
				.querySelector<HTMLElement>('[data-block-line="' + line + '"] [data-tool]')
				?.scrollIntoView({ block: 'nearest' }),
		);
	}
	function removeTool(range: BlockRange) {
		const lines = draft.split('\n');
		lines.splice(range.from, range.to - range.from);
		writingPart = null;
		taskChanged(lines.join('\n'));
	}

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
	<li
		class="frow"
		style:--depth={depth}
		data-object="folder"
		data-id={f.id}
		use:rowMenu={openObject}
	>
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
		{#if !f.sharedBy || isGrantTop(f.id)}
			<button
				type="button"
				class="ic"
				aria-haspopup="menu"
				aria-label={t('notes.folder.actionsOf', { name: f.name })}
				onclick={(e) => menuButton(e)}
				data-folder-more><Icon name="more" size={18} /></button
			>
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
			<li class="frow">
				<button
					type="button"
					class="side-item"
					class:active={place.kind === 'trash'}
					aria-current={place.kind === 'trash' ? 'true' : undefined}
					onclick={() => pick({ kind: 'trash' })}
					data-place="trash"
				>
					<Icon name="trash" size={18} /><span class="label">{t('notes.side.trash')}</span>
				</button>
			</li>
		</ul>
		<h2 class="gh">{t('notes.quick.title')}</h2>
		<ul class="group">
			{#each quickViews as v}
				<li>
					<button type="button" class="side-item" onclick={() => showQuick(v)} data-quick={v}
						><Icon name={quickIcons[v]} size={18} /><span class="label"
							>{t(`notes.quick.${v}`)}</span
						></button
					>
				</li>
			{/each}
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
		{#if allTags.length}
			<h2 class="gh">{t('notes.side.tags')}</h2>
			<div class="tags" data-tags>
				{#each allTags as tg (tg.tag)}<button
						type="button"
						class="tagchip"
						class:active={place.kind === 'tag' && place.tag === tg.tag}
						aria-current={place.kind === 'tag' && place.tag === tg.tag ? 'true' : undefined}
						onclick={() => pick({ kind: 'tag', tag: tg.tag })}
						data-tag-filter={tg.tag}>#{tg.tag}<small>{tg.n}</small></button
					>{/each}
			</div>
		{/if}
	</nav>
{/snippet}

{#snippet noteRow(n: Note, line?: string)}
	<li class="note-entry" data-object="note" data-id={n.id} use:rowMenu={openObject}>
		<button
			type="button"
			class="nrow"
			class:active={selected === n.id}
			aria-current={selected === n.id ? 'true' : undefined}
			onclick={() => void open(n.id)}
			data-note={n.title}
		>
			<span class="ntitle">{titleOf(n)}</span>
			{#if line || (!n.locked && n.excerpt)}<span class="nline" data-cut="excerpt"
					>{line || n.excerpt}</span
				>{/if}
			<span class="meta">
				<span>{when(n.updated)}</span>
				{#if n.folder && folderOf(n.folder)}<span class="tag"
						><Icon name="folder" size={13} />{folderOf(n.folder)?.name}</span
					>{/if}
				{#if n.pinned}<span class="tag"><Icon name="pin" size={13} />{t('notes.pinned')}</span>{/if}
				{#if n.locked}<span class="tag"><Icon name="lock" size={13} />{t('notes.lock.tag')}</span
					>{/if}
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
		<button
			class="ic entry-more"
			type="button"
			aria-haspopup="menu"
			aria-label={t('notes.folder.actionsOf', { name: titleOf(n) })}
			onclick={(e) => menuButton(e)}><Icon name="more" size={18} /></button
		>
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
				<div class="newwrap">
					<button
						type="button"
						class="btn btn-primary"
						disabled={busy}
						onclick={() => void newNote()}
						data-new-note><Icon name="newChat" size={16} />{t('notes.new')}</button
					><button
						type="button"
						class="ic"
						aria-expanded={tplOpen}
						aria-haspopup="menu"
						title={t('notes.tpl.choose')}
						aria-label={t('notes.tpl.choose')}
						onclick={(e) => {
							templatePoint = anchor(e);
							tplOpen = !tplOpen;
						}}
						data-templates><Icon name="chevronDown" size={18} /></button
					>
					{#if tplOpen}
						<ActionMenu
							label={t('notes.tpl.choose')}
							{...templatePoint}
							{compact}
							onclose={() => (tplOpen = false)}
							><div class="menu action-items">
								{#each BUILTIN as k (k)}<button
										type="button"
										role="menuitem"
										onclick={() => void fromTemplate(k)}
										data-template={k}
										><Icon name="fileText" size={17} />{t(
											('notes.tpl.' + k + '.name') as MessageKey,
										)}</button
									>{/each}
								{#if ownTemplates.length}<hr />
									{#each ownTemplates as tn (tn.id)}<button
											type="button"
											role="menuitem"
											onclick={() => void fromTemplate(tn.id)}
											><Icon name="star" size={17} />{titleOf(tn)}</button
										>{/each}{/if}
							</div></ActionMenu
						>
					{/if}
				</div>
			{/if}
			{#if place.kind === 'trash' && listed.length}
				<button
					type="button"
					class="btn small-btn btn-danger"
					onclick={() => (askEmpty = true)}
					data-empty-trash><Icon name="trash" size={15} />{t('notes.trash.empty')}</button
				>
			{/if}
		</div>
		{#if place.kind === 'trash'}
			<p class="muted small">{t('notes.trash.hint', { days: trash?.days ?? 30 })}</p>
		{/if}
		{#if notebook}
			<nav class="sections" aria-label={t('notes.sections.of', { name: notebook.name })}>
				{#if sections.length}
					<button
						type="button"
						data-section={notebook.id}
						aria-current={current?.id === notebook.id ? 'page' : undefined}
						onclick={() => pick({ kind: 'folder', id: notebook.id })}
						>{t('notes.sections.overview')}</button
					>
					{#each sections as section (section.id)}
						<button
							type="button"
							data-object="folder"
							data-id={section.id}
							data-section={section.id}
							use:rowMenu={openObject}
							aria-current={folderPath[1]?.id === section.id ? 'page' : undefined}
							onclick={() => pick({ kind: 'folder', id: section.id })}>{section.name}</button
						>
					{/each}
				{/if}
				{#if !notebook.sharedBy && !notebook.readOnly}
					<button
						type="button"
						class="add-section"
						data-section-new
						title={t('notes.sections.new')}
						aria-label={t('notes.sections.new')}
						onclick={() => newFolder(notebook.id)}
						><Icon name="plus" size={16} />{#if !sections.length}{t(
								'notes.sections.new',
							)}{/if}</button
					>
				{/if}
			</nav>
		{/if}
		<div class="find-row">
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
			</label>{#if place.kind !== 'trash'}<button
					type="button"
					class="ic sortrow"
					aria-label={t('notes.sort.label')}
					title={t('notes.sort.label')}
					aria-haspopup="menu"
					onclick={(e) => {
						sortPoint = anchor(e);
					}}
					data-sort><Icon name="sort" size={18} /></button
				>
				{#if sortPoint}<ActionMenu
						label={t('notes.sort.label')}
						{...sortPoint}
						{compact}
						onclose={() => (sortPoint = null)}
					>
						{#each ['updated', 'created', 'title'] as sort}
							<button
								type="button"
								role="menuitemradio"
								aria-checked={sortBy === sort}
								data-sort-option={sort}
								onclick={() => {
									setSort(sort);
									sortPoint = null;
								}}>{t(('notes.sort.' + sort) as MessageKey)}</button
							>
						{/each}
					</ActionMenu>{/if}{/if}
			<button
				type="button"
				class="ic sortrow"
				aria-label={t('notes.switch.title')}
				title={t('notes.switch.keys')}
				aria-haspopup="dialog"
				onclick={showSwitcher}
				data-switcher><Icon name="columns" size={19} /></button
			>
		</div>
		{#if trashedNote}
			<p class="pasted" role="status">
				<Icon name="trash" size={15} /><span
					>{t('notes.trash.moved', { name: titleOf(trashedNote) })}</span
				>
				<button
					type="button"
					class="btn small-btn"
					onclick={() => trashedNote && void restore(trashedNote)}
					data-trash-undo>{t('notes.undo')}</button
				>
			</p>
		{/if}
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
			<p class="muted none">
				{t(
					place.kind === 'all'
						? 'notes.empty.all'
						: place.kind === 'trash'
							? 'notes.trash.none'
							: 'notes.empty.here',
				)}
			</p>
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

{#snippet rail()}
	<nav class="rail" aria-label={t('notes.side.label')}>
		<button
			type="button"
			class="rentry"
			class:current={place.kind === 'all'}
			aria-current={place.kind === 'all' ? 'page' : undefined}
			title={t('notes.side.all')}
			aria-label={t('notes.side.all')}
			onclick={() => pick({ kind: 'all' })}
			data-rail="all"><Icon name="note" size={19} /></button
		>
		{#if hasShared}<button
				type="button"
				class="rentry"
				class:current={place.kind === 'shared'}
				title={t('notes.side.shared')}
				aria-label={t('notes.side.shared')}
				onclick={() => pick({ kind: 'shared' })}
				data-rail="shared"><Icon name="users" size={19} /></button
			>{/if}
		<button
			type="button"
			class="rentry"
			class:current={place.kind === 'trash'}
			title={t('notes.side.trash')}
			aria-label={t('notes.side.trash')}
			onclick={() => pick({ kind: 'trash' })}
			data-rail="trash"><Icon name="trash" size={19} /></button
		>
		{#each quickViews as v}<button
				type="button"
				class="rentry"
				aria-label={t(`notes.quick.${v}`)}
				title={t(`notes.quick.${v}`)}
				onclick={() => showQuick(v)}
				data-quick={v}><Icon name={quickIcons[v]} size={17} /></button
			>{/each}
		{#each [...own, ...sharedFolders] as f (f.id)}
			<button
				type="button"
				class="rentry"
				class:current={place.kind === 'folder' && place.id === f.id}
				aria-current={place.kind === 'folder' && place.id === f.id ? 'page' : undefined}
				title={f.name}
				aria-label={f.name}
				onclick={() => pick({ kind: 'folder', id: f.id })}
				data-rail-folder={f.name}
				><Icon name="folder" size={19} /><span class="rname" aria-hidden="true"
					>{[...f.name][0]?.toUpperCase()}</span
				></button
			>
		{/each}
		<button
			type="button"
			class="rentry"
			title={t('notes.folder.new')}
			aria-label={t('notes.folder.new')}
			onclick={() => newFolder('')}><Icon name="plus" size={19} /></button
		>
	</nav>
{/snippet}

{#snippet sideFoot(folded: boolean)}
	<button
		type="button"
		class="sfoot"
		title={folded ? t('notes.settings') : undefined}
		aria-label={folded ? t('notes.settings') : undefined}
		onclick={() => (settingsOpen = true)}
		data-notes-settings
		><Icon name="gear" size={17} />{#if !folded}<span>{t('notes.settings')}</span>{/if}</button
	>
{/snippet}

{#snippet agentAside()}
	{#if note && agentOpen && !isLocked}
		<KycePanel
			ctx={{
				from: 'notes',
				items: [{ kind: 'note', id: note.id, label: titleOf(note), ref: { id: note.id } }],
			}}
			quote={agentQuote}
			onclearquote={() => (agentQuote = '')}
			onchanged={() => {
				// A change Kyce made (after the card): read the note again,
				// unless the person is writing in it.
				if (!editing) void reloadNote();
			}}
			onclose={closeAgent}
		/>
	{/if}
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
	{rail}
	aside={!compact && agentOpen && note && !isLocked ? agentAside : undefined}
	bind:asideAvailable
	asideResizeLabel={t('notes.agent.resize')}
	{sideFoot}
	list={listColumn}
	notices={notice ? notices : undefined}
>
	<div class="ncontent" class:landscape data-note-content use:fillDown={compact}>
		{#if compact}
			<button type="button" class="back" onclick={() => void backToList()}
				><Icon name="chevronLeft" size={18} />{heading}</button
			>
		{/if}
		{#if creating}
			<p class="muted" role="status">{t('common.loading')}</p>
		{:else if noteError}
			<p class="notice-error" role="alert">{noteError}</p>
		{:else if note}
			{@const n = note}
			{#if n.trashed}
				<p class="trashed" role="status">
					<Icon name="trash" size={16} /><span
						>{t('notes.trash.in', { when: when(n.trashed) })}</span
					>
					<button
						type="button"
						class="btn small-btn btn-primary"
						disabled={busy}
						onclick={() => void restore(n)}
						data-restore-note>{t('notes.trash.restore')}</button
					>
					<button
						type="button"
						class="btn small-btn btn-danger"
						disabled={busy}
						onclick={() => (askDelete = n)}
						data-forever>{t('notes.trash.forever')}</button
					>
				</p>
			{:else if !sealed}
				<div
					class="tb"
					use:measureToolbar
					class:bottom={compact}
					class:condensed={condensedTools}
					role="toolbar"
					aria-label={t('notes.toolbar')}
				>
					<div class="tb-tools">
						{#if !n.readOnly}
							<button
								type="button"
								class="ic"
								aria-pressed={editing}
								title={editing ? t('notes.view') : t('notes.edit')}
								aria-label={editing ? t('notes.view') : t('notes.edit')}
								onclick={() => {
									void toggleEdit();
								}}
								data-edit><Icon name={editing ? 'eye' : 'edit'} size={19} /></button
							>
							<button
								type="button"
								class="ic"
								title={t('notes.undo')}
								aria-label={t('notes.undo')}
								disabled={undoCount === 0}
								onclick={undo}
								data-undo><Icon name="undo" size={19} /></button
							>
							<button
								type="button"
								class="ic"
								title={t('notes.redo')}
								aria-label={t('notes.redo')}
								disabled={redoStack.length === 0}
								onclick={redo}
								data-redo><Icon name="redo" size={19} /></button
							>
							{#if editing}<button
									type="button"
									class="ic format-trigger"
									title={t('notes.format.title')}
									aria-label={t('notes.format.title')}
									aria-haspopup="dialog"
									onclick={showFormats}
									data-format>Aa</button
								>{/if}
							{#if editing && !compact && toolbarWidth >= 660}
								<select
									class="nf direct-size"
									aria-label={t('notes.type.size')}
									onchange={(e) => applyType('system', Number(e.currentTarget.value))}
								>
									{#each textSizes as px}<option value={px} selected={px === 16}>{px} px</option
										>{/each}
								</select>
								<button
									type="button"
									class="ic direct-type"
									aria-label={t('notes.bold')}
									onclick={() => void addBold()}><b>B</b></button
								>
								<button
									type="button"
									class="ic direct-type"
									aria-label={t('notes.format.italic')}
									onclick={() => {
										const r = caret();
										applyEdit(wrapEdit(draft, r.start, r.end, '*'));
									}}><i>I</i></button
								>
							{/if}

							<span class="tb-sep" aria-hidden="true"></span>
							<button
								type="button"
								class="ic"
								title={t('notes.checklist')}
								aria-label={t('notes.checklist')}
								onclick={() => void addChecklist()}
								data-checklist><Icon name="checklist" size={19} /></button
							>
							<button
								type="button"
								class="ic"
								title={t('notes.attach')}
								aria-label={t('notes.attach')}
								disabled={busy}
								onclick={() => fileInput?.click()}
								data-attach><Icon name="clip" size={19} /></button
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
						{#if withAgent && !isLocked}<button
								type="button"
								class="ic"
								aria-pressed={agentOpen}
								title={t('notes.agent.open')}
								aria-label={t('notes.agent.open')}
								onclick={() => (agentOpen ? closeAgent() : (agentOpen = true))}
								data-agent-open><Icon name="sparkle" size={19} /></button
							>{/if}
						{#if !n.sharedBy && !n.readOnly}<button
								type="button"
								class="ic"
								aria-pressed={isLocked}
								title={isLocked ? t('notes.lock.now') : t('notes.lock.lock')}
								aria-label={isLocked ? t('notes.lock.now') : t('notes.lock.lock')}
								disabled={busy}
								onclick={() => void lockCurrent()}
								data-lock><Icon name={isLocked ? 'lock' : 'unlock'} size={19} /></button
							>{/if}
						<div class="more-wrap">
							<button
								type="button"
								class="ic"
								aria-expanded={moreOpen}
								aria-haspopup="menu"
								title={t('notes.more')}
								aria-label={t('notes.more')}
								onclick={(e) => {
									ctx = null;
									menuPoint = anchor(e);
									moreOpen = !moreOpen;
								}}
								data-more><Icon name="more" size={19} /></button
							>
							{#if moreOpen}
								<ActionMenu
									label={t('notes.more')}
									{...menuPoint}
									{compact}
									onclose={() => (moreOpen = false)}
								>
									<div class="menu action-items">
										<button
											type="button"
											role="menuitem"
											onclick={() => void mark(n.id)}
											data-note-bookmark
											><Icon name="star" size={17} />{t(
												isMarked(n.id) ? 'notes.quick.unmark' : 'notes.quick.mark',
											)}</button
										>
										<button
											type="button"
											role="menuitem"
											onclick={() => showQuick('location')}
											data-note-location
											><Icon name="folder" size={17} />{t('notes.quick.location')}</button
										>
										<button type="button" role="menuitem" onclick={showSwitcher} data-switcher-menu
											><Icon name="columns" size={17} />{t('notes.switch.title')}</button
										>
										{#if condensedTools}
											{#if !n.readOnly}
												<button
													role="menuitem"
													onclick={() => {
														moreOpen = false;
														redo();
													}}
													disabled={!redoStack.length}
													><Icon name="redo" size={17} />{t('notes.redo')}</button
												>
												<button
													role="menuitem"
													onclick={() => {
														moreOpen = false;
														fileInput?.click();
													}}><Icon name="clip" size={17} />{t('notes.attach')}</button
												>
											{/if}
											{#if compact && withAgent && !isLocked}<button
													role="menuitem"
													onclick={() => {
														moreOpen = false;
														agentOpen = true;
													}}><Icon name="sparkle" size={17} />{t('notes.agent.open')}</button
												>{/if}
											{#if !n.sharedBy && !n.readOnly}<button
													role="menuitem"
													disabled={busy}
													onclick={() => {
														moreOpen = false;
														void lockCurrent();
													}}
													><Icon name="lock" size={17} />{t(
														isLocked ? 'notes.lock.now' : 'notes.lock.lock',
													)}</button
												>{/if}
											<hr />
										{/if}
										{#if !n.readOnly}
											<button
												type="button"
												role="menuitem"
												onclick={() => ((moreOpen = false), void addCode())}
												data-code><Icon name="code" size={17} />{t('notes.codeBlock')}</button
											>
											<button
												type="button"
												role="menuitem"
												onclick={() => ((moreOpen = false), void addHeading())}
												><Icon name="fileText" size={17} />{t('notes.heading')}</button
											>
											<button
												type="button"
												role="menuitem"
												onclick={() => ((moreOpen = false), void addBold())}
												><Icon name="edit" size={17} />{t('notes.bold')}</button
											>
											<button
												type="button"
												role="menuitem"
												onclick={() => void openTable()}
												data-table><Icon name="grid" size={17} />{t('notes.table.menu')}</button
											>
											{#if !sourceMode}<button
													type="button"
													role="menuitem"
													onclick={() => {
														moreOpen = false;
														sourceMode = true;
														editing = true;
														writingPart = null;
														void tick().then(() => editor?.focus());
													}}><Icon name="code" size={17} />{t('notes.block.source')}</button
												>{/if}
											{#each blockTypes as kind}
												<button
													type="button"
													role="menuitem"
													onclick={() => addTool(kind)}
													data-insert-tool={kind}
													><Icon name={blockIcons[kind]} size={17} />{t(
														`notes.block.${kind}`,
													)}</button
												>
											{/each}
											<hr />
										{/if}
										<button
											type="button"
											role="menuitem"
											onclick={() => ((moreOpen = false), void togglePin(n))}
											data-pin
											><Icon name="pin" size={17} />{n.pinned
												? t('notes.unpin')
												: t('notes.pin')}</button
										>
										{#if !n.sharedBy}
											<button
												type="button"
												role="menuitem"
												onclick={() => (
													(moreOpen = false),
													(share = { kind: 'note', id: n.id, name: titleOf(n) })
												)}
												hidden={isLocked}
												data-share><Icon name="users" size={17} />{t('notes.share')}</button
											>
											<button
												type="button"
												role="menuitem"
												onclick={() => ((moreOpen = false), openMove(n))}
												data-move><Icon name="folder" size={17} />{t('notes.moveTitle')}</button
											>
										{/if}
										<button
											type="button"
											role="menuitem"
											onclick={() => void openVersions()}
											hidden={isLocked}
											data-versions><Icon name="clock" size={17} />{t('notes.versions')}</button
										>
										{#if isLocked && noteKey}<button
												type="button"
												role="menuitem"
												disabled={busy}
												onclick={() => void removeLock()}
												data-remove-lock
												><Icon name="unlock" size={17} />{t('notes.lock.remove')}</button
											>{/if}
										<button
											type="button"
											role="menuitem"
											onclick={() => downloadMarkdown(n)}
											data-download-md
											><Icon name="download" size={17} />{t('notes.export.md')}</button
										>
										<button
											type="button"
											role="menuitem"
											onclick={() => void printNote()}
											data-print><Icon name="fileText" size={17} />{t('notes.export.print')}</button
										>
										<button
											type="button"
											role="menuitemcheckbox"
											aria-checked={tocOn}
											onclick={() => ((moreOpen = false), setToc(!tocOn))}
											data-toc-toggle
											><Icon name="list" size={17} />{tocOn
												? t('notes.toc.hide')
												: t('notes.toc.show')}</button
										>
										{#if !n.sharedBy && !isLocked}<button
												type="button"
												role="menuitemcheckbox"
												aria-checked={!!n.template}
												onclick={() => void toggleTemplate(n)}
												data-template-toggle
												><Icon name="star" size={17} />{n.template
													? t('notes.tpl.unmark')
													: t('notes.tpl.mark')}</button
											>{/if}
										{#if !n.sharedBy || (!n.readOnly && n.folder)}
											<hr />
											<button
												type="button"
												role="menuitem"
												class="danger"
												onclick={() => ((moreOpen = false), void toTrash(n))}
												data-delete><Icon name="trash" size={17} />{t('notes.delete')}</button
											>
										{:else if n.sharedBy && !n.folder}
											<hr />
											<button
												type="button"
												role="menuitem"
												onclick={() => (
													(moreOpen = false),
													(askLeave = { id: n.id, name: titleOf(n) })
												)}><Icon name="close" size={17} />{t('notes.leave')}</button
											>
										{/if}
									</div></ActionMenu
								>
							{/if}
						</div>
					</div>
					{#if !n.readOnly}
						<div class="tb-save">
							<span
								class:sr-only={compact}
								class="save"
								class:warn={saveState === 'conflict' || saveState === 'error'}
								role="status"
								data-save-state={saveState}>{saveText}</span
							>
							{#if !autosave || saveState === 'error'}
								<button
									type="button"
									class="btn btn-primary small-btn"
									disabled={saveState === 'saved' ||
										saveState === 'saving' ||
										saveState === 'conflict'}
									onclick={() => void flush('explicit')}
									title={t('notes.saveKeys')}
									data-save>{t('notes.saveNow')}</button
								>
							{/if}
						</div>
					{/if}
					{#if !n.readOnly && !condensedTools}
						<div class="insert-ribbon">
							<button type="button" class="insert-button" onclick={() => void openTable()}>
								<Icon name="grid" size={17} />{t('notes.table.menu')}
							</button>
							{#each blockTypes as kind}
								<button
									type="button"
									class="insert-button"
									onclick={() => addTool(kind)}
									data-insert-tool={kind}
								>
									<Icon name={blockIcons[kind]} size={17} />{t(`notes.block.${kind}`)}
								</button>
							{/each}
						</div>
					{/if}
				</div>
			{/if}
			<p class="state">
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
				{#if n.folder && folderOf(n.folder)}<span
						><Icon name="folder" size={14} />{folderOf(n.folder)?.name}</span
					>{/if}
				{#if compact && !n.readOnly && !sealed}<span
						class="save"
						class:warn={saveState === 'conflict' || saveState === 'error'}
						aria-hidden="true">{saveText}</span
					>{/if}
				{#if saveState === 'conflict'}<button
						type="button"
						class="btn small-btn"
						onclick={() => void reloadNote()}>{t('notes.reloadNote')}</button
					>{/if}
			</p>
			{#if pasted}
				<p class="pasted" role="status">
					<Icon name="code" size={15} /><span
						>{t('notes.pastedCode', { lang: pasted.lang.toUpperCase() })}</span
					>
					<button type="button" class="btn small-btn" onclick={undoPaste}>{t('notes.undo')}</button>
				</p>
			{/if}
			{#if sealed}
				<div class="sealed" data-sealed>
					<Icon name="lock" size={36} />
					<h2>{titleOf(n)}</h2>
					<p>{t('notes.lock.sealed')}</p>
					<button
						type="button"
						class="btn btn-primary"
						onclick={() => void unlockOpen()}
						data-unlock>{t('notes.lock.unlock')}</button
					>
				</div>
			{:else if editing && !n.readOnly && (sourceMode || !structured)}
				<textarea
					class="editor"
					bind:this={editor}
					bind:value={draft}
					oninput={() => typed()}
					onkeydown={keyed}
					onpaste={pastedIn}
					ondrop={dropped}
					oncontextmenu={(e) => contextMenu(e, false)}
					onblur={() => void flush()}
					aria-label={t('notes.text')}
					placeholder={t('notes.placeholder')}
					spellcheck={!isLocked}
					data-editor></textarea>
			{:else}
				{#if tocOn && headings.length >= 2}
					{#snippet outline()}
						<ol>
							{#each headings as h (h.id)}<li style:--lvl={h.level - 1}>
									<a
										href={'#' + h.id}
										onclick={(e) => {
											e.preventDefault();
											document.getElementById(h.id)?.scrollIntoView({ block: 'start' });
										}}>{h.text}</a
									>
								</li>{/each}
						</ol>
					{/snippet}
					{#if landscape}
						<details class="toc fold-outline" data-toc>
							<summary>{t('notes.toc.label')}</summary>
							<nav aria-label={t('notes.toc.label')}>{@render outline()}</nav>
						</details>
					{:else}
						<nav class="toc" aria-label={t('notes.toc.label')} data-toc>
							<b>{t('notes.toc.label')}</b>{@render outline()}
						</nav>
					{/if}
				{/if}
				<!-- The checkboxes inside are the controls; a click on one ticks its line. -->
				<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
				<article
					bind:this={readingSurface}
					use:linkCards={[shownHtml, previewOn]}
					use:lockedImages={shownHtml}
					class="md"
					use:rowMenu={openObject}
					onkeydown={(e) => {
						if (e.target instanceof HTMLInputElement && (e.ctrlKey || e.metaKey)) keyed(e);
					}}
					onclick={clickedNote}
					oncontextmenu={(e) => {
						if (!e.defaultPrevented)
							contextMenu(
								e,
								!(e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLInputElement),
							);
					}}
					ondblclick={(e) => {
						if (
							!structured &&
							!n.readOnly &&
							!n.trashed &&
							!(e.target as Element).closest('a,input,button') &&
							!window.getSelection()?.toString()
						)
							void ensureEditing();
					}}
					data-note-view
				>
					{#if draft.trim()}
						{#if !structured}
							{@html shownHtml}
						{:else}
							{#each pieces as p, i}
								{#if p.tool}
									{@const range = p.tool}
									{@const ref = range.block.kind + ':' + (range.block.key ?? range.from)}
									{#key n.id + ':' + ref}
										<div data-block-line={range.from} data-block-ref={ref} tabindex="-1">
											<NoteTool
												block={range.block}
												files={n.attachments ?? []}
												{loadPdf}
												marked={isMarked(n.id, ref)}
												onmark={() => void mark(n.id, ref)}
												readOnly={!!n.readOnly || !!n.trashed || saveState === 'conflict'}
												onchange={(block) => taskChanged(replaceBlock(draft, range, block))}
												onwrite={() => void writePiece(i + 1)}
												onremove={() => removeTool(range)}
											/>
										</div>
									{/key}
								{:else if p.kind === 'table'}
									{#if n.readOnly || n.trashed}
										<div>{@html pieceHtml(p)}</div>
									{:else}
										<div data-doc-table data-doc-line={p.from}>
											<DocumentTable
												noteId={n.id}
												value={p.value}
												{compact}
												readonly={saveState === 'conflict'}
												onposition={(offset, field) => {
													inlineField = field;
													editor = null;
													editing = true;
													docOffset = p.start + offset;
													writingPart = null;
												}}
												onchange={(v) => changePiece(p, v)}
											/>
										</div>
									{/if}
								{:else if p.kind === 'task'}
									{@const label = taskText(p.value)}
									{@const prefix = p.value.slice(0, p.value.length - label.length)}
									{@const done = /\[[xX]\]/.test(prefix)}
									<li
										class="n-task"
										class:done
										data-object="task"
										data-start={p.from}
										data-end={p.itemEnd}
										data-doc-line={p.from}
									>
										<input
											type="checkbox"
											class="n-check"
											data-doc-field
											data-line={p.from}
											checked={done}
											disabled={!!n.readOnly || !!n.trashed || saveState === 'conflict'}
											aria-label={label || t('notes.task.empty')}
											onchange={() => taskChanged(toggleLine(draft, p.from))}
										/>
										{#if n.readOnly || n.trashed}<span class="task-label"
												>{@html inlineNote(label, n.id)}</span
											>
										{:else}
											<span class="inline-label" class:formatted={rich(label)}
												><input
													class="task-label inline-task"
													data-doc-field
													data-doc-task
													aria-label={t('notes.task.edit')}
													placeholder={t('notes.task.empty')}
													value={label}
													readonly={saveState === 'conflict'}
													onfocus={(e) => {
														inlineField = e.currentTarget;
														editing = true;
														editor = null;
														docOffset = p.start + prefix.length;
														writingPart = null;
													}}
													oninput={(e) =>
														changePiece(
															p,
															(prefix.endsWith(' ') ? prefix : prefix + ' ') +
																e.currentTarget.value,
														)}
													onkeydown={(e) => {
														if (e.key === 'Enter' && !e.isComposing) {
															e.preventDefault();
															nextTask(p);
														}
													}}
												/>{#if rich(label)}<span class="inline-rendered"
														>{@html inlineNote(label, n.id)}</span
													>{/if}</span
											>
											<button
												class="task-more"
												aria-haspopup="menu"
												aria-label={t('notes.task.actions')}
												onclick={(e) => {
													e.stopPropagation();
													menuButton(e, e.currentTarget.parentElement!);
												}}>⋯</button
											>
										{/if}
									</li>
								{:else if !n.readOnly && !n.trashed && ((writingPart?.id === n.id && writingPart.index === i) || (!p.value.trim() && (i === pieces.length - 1 || pieces[i - 1]?.kind === 'tool' || pieces[i + 1]?.kind === 'tool')))}
									{@const active = writingPart?.id === n.id && writingPart.index === i}
									<div data-note-part={i}>
										<textarea
											class="doc-text"
											class:doc-space={!p.value.trim()}
											data-block-writing={active || undefined}
											data-doc-gap={!p.value.trim() || undefined}
											data-doc-offset={p.start}
											data-editor={active || undefined}
											aria-label={t('notes.text')}
											rows="1"
											value={p.value}
											readonly={saveState === 'conflict'}
											onfocus={(e) => {
												editor = partEditor = e.currentTarget;
												docOffset = p.start;
												editing = true;
												writingPart = { id: n.id, index: i };
											}}
											oninput={(e) => changePiece(p, e.currentTarget.value)}
											onkeydown={keyed}
											onpaste={pastedIn}
											ondrop={dropped}></textarea>
									</div>
								{:else if p.value.trim()}
									<div data-note-part={i}>{@html pieceHtml(p)}</div>
								{/if}
							{/each}
						{/if}
					{:else}
						<p class="muted">{t('notes.emptyNote')}</p>
					{/if}
				</article>
			{/if}
			{#if !sealed && !sourceMode && !n.readOnly && !n.trashed && rendered.total > 0}
				<div class="task-footer">
					<span class="progress-count"
						>{t('notes.task.progress', { done: rendered.done, total: rendered.total })}</span
					>
					<button type="button" class="task-add" onclick={appendTask} data-add-task
						><Icon name="plus" size={17} />{t('notes.task.add')}</button
					>
				</div>
			{/if}
			{#if !sealed && !editing && backlinks.length}
				<h3 class="gh"><Icon name="link" size={14} />{t('notes.backlinks')}</h3>
				<ul class="group" data-backlinks>
					{#each backlinks as b (b.id)}<li>
							<button type="button" class="nrow" onclick={() => void open(b.id)}
								><span class="ntitle">{titleOf(b)}</span></button
							>
						</li>{/each}
				</ul>
			{/if}
			{#if !sealed && n.attachments.length}
				<h3 class="gh">{t('notes.attachments')}</h3>
				<ul class="group atts">
					{#each n.attachments as a (a.id)}
						<li class="att" data-object="file" data-id={a.id} use:rowMenu={openObject}>
							<Icon name={a.type.startsWith('image/') ? 'photo' : 'file'} size={18} />
							{#if a.encrypted}<button
									type="button"
									class="aname linklike"
									onclick={() => void downloadEncrypted(a)}>{a.name}</button
								>{:else}<a href={attachmentURL(n.id, a.id, true)} download={a.name} class="aname"
									>{a.name}</a
								>{/if}
							<span class="muted small">{formatBytes(a.size)}</span>
							{#if TEXT_EXT.test(a.name) && a.size <= 256 * 1024}<button
									type="button"
									class="btn small-btn"
									onclick={() => void viewText(n.id, a)}
									data-view-file>{t('notes.file.view')}</button
								>{/if}
							<button
								type="button"
								class="ic"
								aria-haspopup="menu"
								aria-label={t('notes.folder.actionsOf', { name: a.name })}
								onclick={(e) => menuButton(e)}><Icon name="more" size={17} /></button
							>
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

{#if switcherOpen && view}<NoteSwitcher
		notes={view.notes}
		folders={view.folders}
		onopen={(id) => void switchTo(id)}
		onclose={() => (switcherOpen = false)}
	/>{/if}
{#if formatSelection && editing && !sealed}<FormatSheet
		onapply={applyFormat}
		ontype={applyType}
		onclose={() => (formatSelection = null)}
	/>{/if}

{#if objectMenu}
	<ActionMenu
		label={objectMenu.label}
		x={objectMenu.x}
		y={objectMenu.y}
		{compact}
		onclose={() => (objectMenu = null)}
	>
		{#each objectMenu.actions as action}
			<button
				type="button"
				role="menuitem"
				disabled={action.disabled}
				class:danger={action.danger}
				onclick={() => {
					objectMenu = null;
					action.run();
				}}><Icon name={action.icon} size={18} />{action.label}</button
			>
		{/each}
	</ActionMenu>
{/if}

{#if taskForm && note && !sealed}
	<Dialog
		title={t(taskForm.kind === 'add' ? 'notes.task.add' : 'notes.task.edit')}
		onclose={() => (taskForm = null)}
	>
		<form
			class="dform"
			onsubmit={(e) => {
				e.preventDefault();
				submitTask();
			}}
		>
			<label class="stack"
				><span>{t('notes.task.title')}</span>
				<!-- svelte-ignore a11y_autofocus -->
				<input
					class="nf"
					autofocus
					bind:this={taskField}
					bind:value={taskValue}
					placeholder={t('notes.task.empty')}
					data-task-input
					onkeydown={(e) => {
						if (e.key === 'Enter' && !e.isComposing) {
							e.preventDefault();
							submitTask(true);
						}
					}}
				/>
			</label>
			{#if taskAdded}<p role="status">{taskAdded}</p>{/if}
			<div class="dialog-actions">
				<button class="btn" type="button" onclick={() => (taskForm = null)}
					>{t('common.close')}</button
				>
				<button
					class="btn btn-primary"
					disabled={!taskValue.trim() || saveState === 'conflict'}
					data-task-submit>{t(taskForm.kind === 'add' ? 'notes.task.add' : 'notes.done')}</button
				>
			</div>
		</form>
	</Dialog>
{/if}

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

{#if askCreate}
	<Dialog title={t('notes.link.createTitle')} onclose={() => (askCreate = '')}>
		<p>{t('notes.link.createText', { name: askCreate })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (askCreate = '')}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn btn-primary"
				onclick={() => void createLinked()}
				data-create-linked>{t('notes.new')}</button
			>
		</div>
	</Dialog>
{/if}

{#if askEmpty}
	<Dialog title={t('notes.trash.emptyTitle')} locked={busy} onclose={() => (askEmpty = false)}>
		<p>{t('notes.trash.emptyText', { n: trash?.notes.length ?? 0 })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (askEmpty = false)}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn btn-danger"
				onclick={() => void confirmEmpty()}
				data-empty-confirm>{t('notes.trash.empty')}</button
			>
		</div>
	</Dialog>
{/if}

{#if tableDialog}
	<Dialog title={t('notes.table.title')} onclose={() => (tableDialog = null)}>
		<div class="tgrid" style:--cols={tableDialog.rows[0]?.length ?? 1} data-table-grid>
			{#each tableDialog.rows as row, r (r)}
				{#each row as _cell, c (c)}<input
						class="nf"
						class:head={r === 0}
						bind:value={tableDialog.rows[r][c]}
						aria-label={t('notes.table.cell', { row: r + 1, col: c + 1 })}
					/>{/each}
			{/each}
		</div>
		<div class="tactions">
			<button
				type="button"
				class="btn small-btn"
				onclick={() =>
					tableDialog &&
					(tableDialog.rows = [...tableDialog.rows, tableDialog.rows[0].map(() => '')])}
				data-table-row><Icon name="plus" size={15} />{t('notes.table.addRow')}</button
			>
			<button
				type="button"
				class="btn small-btn"
				onclick={() =>
					tableDialog &&
					(tableDialog.rows = tableDialog.rows.map((r, i) => [
						...r,
						i === 0 ? t('notes.table.column', { n: r.length + 1 }) : '',
					]))}
				data-table-col><Icon name="plus" size={15} />{t('notes.table.addCol')}</button
			>
			<button
				type="button"
				class="btn small-btn"
				disabled={tableDialog.rows.length <= 2}
				onclick={() => tableDialog && (tableDialog.rows = tableDialog.rows.slice(0, -1))}
				><Icon name="minus" size={15} />{t('notes.table.delRow')}</button
			>
			<button
				type="button"
				class="btn small-btn"
				disabled={(tableDialog.rows[0]?.length ?? 1) <= 1}
				onclick={() =>
					tableDialog && (tableDialog.rows = tableDialog.rows.map((r) => r.slice(0, -1)))}
				><Icon name="minus" size={15} />{t('notes.table.delCol')}</button
			>
		</div>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (tableDialog = null)}
				>{t('common.cancel')}</button
			>
			<button type="button" class="btn btn-primary" onclick={tableApply} data-table-apply
				>{t('notes.table.apply')}</button
			>
		</div>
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

<NavigationGuard dirty={unsaved} />
<svelte:window onkeydown={closeMenus} />

{#if passage && withAgent && !agentOpen && !isLocked && !note?.trashed && !ctx && !objectMenu && !formatSelection && !switcherOpen}
	<button
		type="button"
		class="passage-action"
		style:left={passage.x + 'px'}
		style:top={passage.y + 'px'}
		onmousedown={(e) => e.preventDefault()}
		onclick={() => passage && askPassage(passage.text)}
		data-ask-passage><Icon name="sparkle" size={16} />{t('notes.agent.askPassage')}</button
	>
{/if}
{#if ctx}
	<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
	<div
		class="ctx-cover"
		onclick={() => (ctx = null)}
		oncontextmenu={(e) => (e.preventDefault(), (ctx = null))}
	></div>
	<div
		class="menu ctx"
		role="menu"
		aria-label={t('notes.ctx.label')}
		style:left="{ctx.x}px"
		style:top="{ctx.y}px"
	>
		{#if ctx.quote && withAgent && !isLocked}
			<button
				type="button"
				role="menuitem"
				onclick={() => ctx?.quote && askPassage(ctx.quote)}
				data-ask-passage-menu><Icon name="sparkle" size={17} />{t('notes.agent.askPassage')}</button
			>
		{/if}
		{#if ctx.view}
			<button type="button" role="menuitem" onclick={() => void ctxRun('copy')}
				><Icon name="copy" size={17} />{t('notes.ctx.copy')}</button
			>
			{#if note && !note.readOnly}
				<button type="button" role="menuitem" onclick={() => void ctxRun('edit')}
					><Icon name="edit" size={17} />{t('notes.edit')}</button
				>
			{/if}
		{:else}
			<button type="button" role="menuitem" onclick={() => void ctxRun('cut')}
				><Icon name="cut" size={17} />{t('notes.ctx.cut')}</button
			>
			<button type="button" role="menuitem" onclick={() => void ctxRun('copy')}
				><Icon name="copy" size={17} />{t('notes.ctx.copy')}</button
			>
			{#if canPaste}<button type="button" role="menuitem" onclick={() => void ctxRun('paste')}
					><Icon name="paste" size={17} />{t('notes.ctx.paste')}</button
				>{/if}
			<hr />
			<button
				type="button"
				role="menuitem"
				disabled={undoCount === 0}
				onclick={() => void ctxRun('undo')}><Icon name="undo" size={17} />{t('notes.undo')}</button
			>
			<button
				type="button"
				role="menuitem"
				disabled={!redoStack.length}
				onclick={() => void ctxRun('redo')}><Icon name="redo" size={17} />{t('notes.redo')}</button
			>
			<hr />
			<button type="button" role="menuitem" onclick={() => void ctxRun('bold')}
				><Icon name="edit" size={17} />{t('notes.bold')}</button
			>
			<button type="button" role="menuitem" onclick={() => void ctxRun('heading')}
				><Icon name="fileText" size={17} />{t('notes.heading')}</button
			>
			<button type="button" role="menuitem" onclick={() => void ctxRun('checklist')}
				><Icon name="checklist" size={17} />{t('notes.checklist')}</button
			>
			<button type="button" role="menuitem" onclick={() => void openTable()}
				><Icon name="grid" size={17} />{t('notes.table.menu')}</button
			>
			<button type="button" role="menuitem" onclick={() => void ctxRun('code')}
				><Icon name="code" size={17} />{t('notes.ctx.code')}</button
			>
			<button type="button" role="menuitem" onclick={() => void ctxRun('attach')}
				><Icon name="clip" size={17} />{t('notes.attach')}</button
			>
		{/if}
	</div>
{/if}

{#if askSave}
	<Dialog title={t('notes.ask.title')} onclose={() => void answerSave('stay')}>
		<p>{t('notes.ask.text', { name: askSave.title })}</p>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => void answerSave('stay')}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn btn-danger"
				onclick={() => void answerSave('drop')}
				data-ask-drop>{t('notes.ask.drop')}</button
			>
			<button
				type="button"
				class="btn btn-primary"
				onclick={() => void answerSave('save')}
				data-ask-save>{t('notes.saveNow')}</button
			>
		</div>
	</Dialog>
{/if}

{#if quickView && view}
	<QuickWorkspace
		view={quickView}
		notes={view.notes}
		{folders}
		entries={shortcuts}
		recent={recentIDs}
		active={note}
		modify={modifyShortcut}
		onopen={jumpQuick}
		ontoggle={completeQuick}
		activeDraft={note && !sealed && !note.locked ? draft : null}
		onfilter={(q) => {
			quickView = null;
			pick({ kind: 'filter', query: q });
		}}
		onclose={() => (quickView = null)}
	/>
{/if}
{#if settingsOpen}
	<Dialog title={t('notes.settings')} onclose={() => (settingsOpen = false)}>
		<fieldset class="notes-display">
			<legend>{t('notes.display.heading')}</legend>
			<label class="display-row">
				<span>{t('notes.display.mode')}</span>
				<select
					class="nf"
					value={display.mode}
					onchange={(e) => {
						const mode = e.currentTarget.value;
						if (mode === 'auto' || mode === 'light' || mode === 'dark')
							changeDisplay({ ...display, mode });
					}}
					data-notes-mode
				>
					<option value="auto">{t('notes.display.auto')}</option>
					<option value="light">{t('notes.display.light')}</option>
					<option value="dark">{t('notes.display.dark')}</option>
				</select>
			</label>
			<label class="display-slider">
				<span class="display-row"
					><span>{t('notes.display.opacity')}</span><span>{display.opacity} %</span></span
				>
				<input
					type="range"
					min="0"
					max="100"
					step="1"
					value={display.opacity}
					aria-label={t('notes.display.opacity')}
					aria-valuetext={t('notes.display.values', {
						opacity: display.opacity,
						transparency: 100 - display.opacity,
					})}
					oninput={(e) => changeDisplay({ ...display, opacity: e.currentTarget.valueAsNumber })}
					data-notes-opacity
				/>
				<small class="muted"
					>{t('notes.display.transparency', { value: 100 - display.opacity })}</small
				>
			</label>
		</fieldset>
		<label class="setting">
			<input
				type="checkbox"
				checked={autosave}
				onchange={(e) => setAutosave((e.currentTarget as HTMLInputElement).checked)}
				data-autosave
			/>
			<span><b>{t('notes.autosave')}</b><small>{t('notes.autosaveHint')}</small></span>
		</label>
		<label class="setting">
			<input
				type="checkbox"
				checked={previewOn}
				onchange={(e) => setPreview((e.currentTarget as HTMLInputElement).checked)}
				data-preview-toggle
			/>
			<span><b>{t('notes.preview.label')}</b><small>{t('notes.preview.hint')}</small></span>
		</label>
		<p class="muted small">{t('notes.settingsDevice')}</p>
		<h3 class="gh">{t('notes.lock.title')}</h3>
		<p class="muted small">{t('notes.lock.manageHint')}</p>
		<div class="tactions">
			<button
				type="button"
				class="btn small-btn"
				onclick={() => ((settingsOpen = false), void manageLock())}
				data-manage-lock><Icon name="lock" size={15} />{t('notes.lock.manage')}</button
			>
		</div>
		<h3 class="gh">{t('notes.transfer.title')}</h3>
		<div class="tactions">
			<a class="btn small-btn" href={exportURL} download data-export
				><Icon name="download" size={15} />{t('notes.export.all')}</a
			>
			<label class="btn small-btn" class:disabled={importing}
				><Icon name="upload" size={15} />{t('notes.import.label')}<input
					type="file"
					accept=".zip,.jex,.md,.markdown,.txt"
					hidden
					disabled={importing}
					onchange={importFile}
					data-import
				/></label
			>
		</div>
		<p class="muted small">{t('notes.import.hint')}</p>
		{#if imported}<p role="status" data-imported>{imported}</p>{/if}
		<div class="dialog-actions">
			<button type="button" class="btn btn-primary" onclick={() => (settingsOpen = false)}
				>{t('common.close')}</button
			>
		</div>
	</Dialog>
{/if}

{#if unlockDlg}
	<Dialog
		title={t('notes.lock.unlockTitle')}
		locked={unlockDlg.busy}
		onclose={() => (unlockDlg = null)}
	>
		<div class="lockform" data-unlock-dialog>
			{#if has(unlockDlg.ring, 'passkey')}
				<button
					type="button"
					class="btn"
					disabled={unlockDlg.busy}
					onclick={() => void tryUnlock('passkey')}
					data-unlock-passkey><Icon name="key" size={16} />{t('notes.lock.withPasskey')}</button
				>
			{/if}
			{#if has(unlockDlg.ring, 'pin')}
				<form class="row" onsubmit={(e) => (e.preventDefault(), void tryUnlock('pin'))}>
					<input
						class="nf"
						type="password"
						inputmode="numeric"
						autocomplete="off"
						bind:value={unlockDlg.pin}
						aria-label={t('notes.lock.pin')}
						placeholder={t('notes.lock.pin')}
						data-unlock-pin
					/>
					<button type="submit" class="btn btn-primary" disabled={unlockDlg.busy || !unlockDlg.pin}
						>{t('notes.lock.unlock')}</button
					>
				</form>
			{/if}
			{#if has(unlockDlg.ring, 'password')}
				<form class="row" onsubmit={(e) => (e.preventDefault(), void tryUnlock('password'))}>
					<input
						class="nf"
						type="password"
						autocomplete="current-password"
						bind:value={unlockDlg.password}
						aria-label={t('notes.lock.password')}
						placeholder={t('notes.lock.password')}
						data-unlock-password
					/>
					<button
						type="submit"
						class="btn btn-primary"
						disabled={unlockDlg.busy || !unlockDlg.password}>{t('notes.lock.unlock')}</button
					>
				</form>
			{/if}
			{#if unlockDlg.showRecovery}
				<form class="row" onsubmit={(e) => (e.preventDefault(), void tryUnlock('recovery'))}>
					<input
						class="nf"
						autocomplete="off"
						bind:value={unlockDlg.recovery}
						aria-label={t('notes.lock.recovery')}
						placeholder="XXXX-XXXX-XXXX-XXXX-XXXX-XXXX"
						data-unlock-recovery
					/>
					<button
						type="submit"
						class="btn btn-primary"
						disabled={unlockDlg.busy || !unlockDlg.recovery}>{t('notes.lock.unlock')}</button
					>
				</form>
			{:else}
				<button
					type="button"
					class="linklike"
					onclick={() => unlockDlg && (unlockDlg.showRecovery = true)}
					data-show-recovery>{t('notes.lock.useRecovery')}</button
				>
			{/if}
			{#if unlockDlg.busy}<p class="muted small" role="status">{t('notes.lock.working')}</p>{/if}
			{#if unlockDlg.error}<p class="notice-error" role="alert">{unlockDlg.error}</p>{/if}
		</div>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (unlockDlg = null)}
				>{t('common.cancel')}</button
			>
		</div>
	</Dialog>
{/if}

{#if setupDlg}
	<Dialog
		title={t('notes.lock.setupTitle')}
		locked={setupDlg.busy}
		onclose={() => (setupDlg = null)}
	>
		{#if setupDlg.step === 'choose'}
			<div class="lockform" data-setup>
				<p>{t('notes.lock.setupIntro')}</p>
				<label class="stack"
					><span>{t('notes.lock.newPin')}</span><input
						class="nf"
						type="password"
						inputmode="numeric"
						autocomplete="off"
						bind:value={setupDlg.pin}
						data-setup-pin
					/></label
				>
				<label class="stack"
					><span>{t('notes.lock.pinAgain')}</span><input
						class="nf"
						type="password"
						inputmode="numeric"
						autocomplete="off"
						bind:value={setupDlg.pin2}
						data-setup-pin2
					/></label
				>
				<label class="setting">
					<input type="checkbox" bind:checked={setupDlg.usePassword} data-setup-use-password />
					<span
						><b>{t('notes.lock.usePassword')}</b><small>{t('notes.lock.usePasswordHint')}</small
						></span
					>
				</label>
				{#if setupDlg.usePassword}<input
						class="nf"
						type="password"
						autocomplete="current-password"
						bind:value={setupDlg.password}
						aria-label={t('notes.lock.password')}
						placeholder={t('notes.lock.password')}
						data-setup-password
					/><input
						class="nf"
						type="password"
						autocomplete="new-password"
						bind:value={setupDlg.password2}
						aria-label={t('notes.lock.passwordAgain')}
						placeholder={t('notes.lock.passwordAgain')}
						data-setup-password2
					/>{/if}
				<div class="row">
					<button type="button" class="btn" onclick={() => void setupPasskey()} data-setup-passkey
						><Icon name="key" size={16} />{setupDlg.passkey
							? t('notes.lock.passkeyAdded')
							: t('notes.lock.addPasskey')}</button
					>
				</div>
				{#if setupDlg.passkeyNote}<p class="muted small" role="status">
						{setupDlg.passkeyNote}
					</p>{/if}
				{#if setupDlg.error}<p class="notice-error" role="alert">{setupDlg.error}</p>{/if}
			</div>
			<div class="dialog-actions">
				<button type="button" class="btn" onclick={() => (setupDlg = null)}
					>{t('common.cancel')}</button
				>
				<button
					type="button"
					class="btn btn-primary"
					onclick={() => void setupNext()}
					data-setup-next>{t('notes.lock.next')}</button
				>
			</div>
		{:else}
			<div class="lockform" data-setup-recovery>
				<p>{t('notes.lock.recoveryIntro')}</p>
				<p class="reckey" data-recovery-key>{setupDlg.recovery}</p>
				<div class="row">
					<button
						type="button"
						class="btn small-btn"
						onclick={() =>
							setupDlg && void navigator.clipboard?.writeText(setupDlg.recovery).catch(() => {})}
						><Icon name="copy" size={15} />{t('notes.ctx.copy')}</button
					>
				</div>
				<label class="setting">
					<input type="checkbox" bind:checked={setupDlg.stored} data-recovery-stored />
					<span><b>{t('notes.lock.stored')}</b></span>
				</label>
				{#if setupDlg.error}<p class="notice-error" role="alert">{setupDlg.error}</p>{/if}
			</div>
			<div class="dialog-actions">
				<button type="button" class="btn" onclick={() => setupDlg && (setupDlg.step = 'choose')}
					>{t('notes.lock.back')}</button
				>
				<button
					type="button"
					class="btn btn-primary"
					disabled={!setupDlg.stored || setupDlg.busy}
					onclick={() => void setupFinish()}
					data-setup-finish>{t('notes.lock.finish')}</button
				>
			</div>
		{/if}
	</Dialog>
{/if}

{#if (compact || !asideAvailable) && agentOpen && note && !isLocked}
	<Dialog title={t('notes.agent.title')} onclose={closeAgent}>
		<div class="agentsheet">{@render agentAside()}</div>
	</Dialog>
{/if}

{#if textView}
	<Dialog title={textView.name} onclose={() => (textView = null)}>
		{#if textView.error}<p class="notice-error" role="alert">{textView.error}</p>
		{:else if !textView.html}<p class="muted" role="status">{t('common.loading')}</p>
		{:else}
			<div class="md">
				<div class="n-code" data-lang={textView.lang}>
					<!-- eslint-disable-next-line svelte/no-at-html-tags -->
					<!-- svelte-ignore a11y_no_noninteractive_tabindex (a long file scrolls with the keys) -->
					<pre tabindex="0" data-file-text><code>{@html textView.html}</code></pre>
				</div>
			</div>
		{/if}
		<div class="dialog-actions">
			<button type="button" class="btn btn-primary" onclick={() => (textView = null)}
				>{t('common.close')}</button
			>
		</div>
	</Dialog>
{/if}

{#if moveDialog !== null}
	<Dialog title={t('notes.moveTitle')} onclose={() => (moveDialog = null)}>
		<label class="stack">
			<span>{t('notes.moveTo')}</span>
			<select class="nf" bind:value={moveDialog} data-move-select>
				<option value="">{t('notes.top')}</option>
				{#each ownFolders as f (f.id)}
					<option value={f.id}>{'  '.repeat(depthOf(folders, f.id))}{f.name}</option>
				{/each}
			</select>
		</label>
		<div class="dialog-actions">
			<button type="button" class="btn" onclick={() => (moveDialog = null)}
				>{t('common.cancel')}</button
			>
			<button
				type="button"
				class="btn btn-primary"
				onclick={() => {
					const to = moveDialog ?? '';
					moveDialog = null;
					void moveTo(to);
				}}>{t('notes.move')}</button
			>
		</div>
	</Dialog>
{/if}

{#if versions}
	<Dialog title={t('notes.versions')} onclose={() => (versions = null)}>
		{#if versions.error}<p class="notice-error" role="alert">{versions.error}</p>{/if}
		{#if versions.shown}
			<p class="muted small">
				{t('notes.versionOf', {
					when: when(versions.shown.saved),
				})}{#if versions.shown.by}{' · '}{t('notes.by', { name: versions.shown.by })}{/if}
			</p>
			<pre class="vtext" data-version-text>{versions.shown.text}</pre>
			<div class="dialog-actions">
				<button
					type="button"
					class="btn"
					onclick={() => versions && (versions = { ...versions, shown: null })}
					>{t('notes.versionsBack')}</button
				>
				{#if note && !note.readOnly}<button
						type="button"
						class="btn btn-primary"
						onclick={() => void restoreVersion()}
						data-restore>{t('notes.restore')}</button
					>{/if}
			</div>
		{:else if !versions.list}
			<p class="muted" role="status">{t('common.loading')}</p>
		{:else if !versions.list.length}
			<p class="muted">{t('notes.versionsNone')}</p>
		{:else}
			<p class="muted small">{t('notes.versionsHint')}</p>
			<ul class="group vlist">
				{#each versions.list as v (v.rev)}
					<li>
						<button
							type="button"
							class="nrow"
							onclick={() => void showVersion(v)}
							data-version={v.rev}
						>
							<span class="ntitle">{when(v.saved)}</span>
							<span class="meta"
								><span>{v.title || t('notes.untitled')}</span>{#if v.by}<span
										>{t('notes.by', { name: v.by })}</span
									>{/if}<span>{formatBytes(v.size)}</span></span
							>
						</button>
					</li>
				{/each}
			</ul>
			<div class="dialog-actions">
				<button type="button" class="btn btn-primary" onclick={() => (versions = null)}
					>{t('common.close')}</button
				>
			</div>
		{/if}
	</Dialog>
{/if}

<style>
	.doc-space {
		display: block;
		width: 100%;
		min-height: 44px;
		border: 0;
		background: transparent;
		cursor: text;
	}
	.doc-text {
		width: 100%;
		min-height: 44px;
		background: transparent;
		color: inherit;
		font: inherit;
		border: 0;
		resize: none;
	}
	.inline-label {
		position: relative;
		display: block;
	}
	.inline-rendered {
		position: absolute;
		inset: 0;
		align-content: center;
		pointer-events: none;
		overflow: hidden;
	}
	.inline-rendered :global(a) {
		pointer-events: auto;
	}
	.inline-label.formatted:not(:focus-within) .inline-task {
		color: transparent;
	}
	.inline-label:focus-within .inline-rendered {
		display: none;
	}
	.inline-task {
		width: 100%;
		min-width: 0;
		background: transparent;
		color: inherit;
		font: inherit;
		line-height: 1.4;
		border: 0;
		min-height: 32px;
	}
	.md :global(li.n-task:has(.inline-task)) {
		list-style: none;
		padding-inline-end: 44px;
	}

	.md :global(.n-font-system) {
		font-family: var(--font-sans);
	}
	.md :global(.n-font-serif) {
		font-family: Georgia, serif;
	}
	.md :global(.n-font-mono) {
		font-family: var(--font-mono);
	}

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
	/* The note fills its column: on the phone the toolbar sits at the
	   bottom of the screen, also under a short note. */
	.ncontent {
		min-height: var(--fill, 100%);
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
		font-size: var(--text-sm);
		font-weight: 400;
	}
	.count {
		color: var(--text);
		font-size: var(--text-sm);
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
	.lhead .btn {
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
	.search input::placeholder {
		color: var(--text);
		opacity: 0.75;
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
	/* 1.58 (PLAN §146, owner: "zu groß gemacht"): one slim row of icons
	   without frames, the rest in the ⋯ menu, "Speichern" on the right. */
	.tb {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-1) var(--space-2);
		padding: 2px 0 var(--space-1);
		border-bottom: 1px solid var(--srow-line);
	}
	.tb.bottom {
		order: 99;
		position: sticky;
		bottom: 0;
		z-index: 2;
		margin: auto calc(-1 * var(--space-3)) 0;
		padding: var(--space-1) var(--space-3) calc(var(--space-1) + env(safe-area-inset-bottom, 0px));
		border-bottom: 0;
		border-top: 1px solid var(--srow-line);
		background: color-mix(in srgb, var(--bg, var(--surface)) 82%, transparent);
		-webkit-backdrop-filter: blur(18px) saturate(1.4);
		backdrop-filter: blur(18px) saturate(1.4);
	}
	.tb-tools,
	.tb-save {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 2px;
	}
	.tb-save {
		gap: var(--space-2);
		font-size: var(--text-sm);
	}
	.tb-sep {
		width: 1px;
		height: 20px;
		margin: 0 4px;
		background: var(--srow-line);
	}
	.tb .ic {
		width: 36px;
		height: 36px;
	}
	.editor:focus-visible {
		box-shadow: inset 2px 0 0 var(--accent);
	}
	.ic:disabled {
		opacity: 0.4;
		cursor: default;
		background: none;
	}
	.ic[aria-pressed='true'] {
		color: var(--accent-text, var(--accent));
	}
	.more-wrap {
		position: relative;
	}
	.menu {
		position: absolute;
		z-index: 30;
		top: calc(100% + 4px);
		left: 0;
		min-width: 220px;
		max-width: min(320px, calc(100vw - 24px));
		display: flex;
		flex-direction: column;
		padding: 6px;
		border-radius: 14px;
		background: color-mix(in srgb, var(--surface, var(--bg)) 92%, transparent);
		-webkit-backdrop-filter: blur(24px) saturate(1.5);
		backdrop-filter: blur(24px) saturate(1.5);
		border: 1px solid color-mix(in srgb, var(--text) 12%, transparent);
		box-shadow: 0 12px 34px rgb(0 0 0 / 0.28);
	}
	.menu.ctx {
		position: fixed;
		z-index: 1000;
	}
	.menu button {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-height: 36px;
		padding: 0 var(--space-2);
		border: 0;
		border-radius: 8px;
		background: none;
		color: var(--text);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.menu button:hover:not(:disabled),
	.menu button:focus-visible {
		background: color-mix(in srgb, var(--accent) 16%, transparent);
	}
	.menu button:disabled {
		opacity: 0.45;
		cursor: default;
	}
	.menu button.danger {
		color: var(--danger-text, var(--danger, var(--text)));
	}
	.menu hr {
		width: 100%;
		margin: 4px 0;
		border: 0;
		border-top: 1px solid var(--srow-line);
	}
	.ctx-cover {
		position: fixed;
		inset: 0;
		z-index: 999;
	}
	.pasted {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		margin: 0;
		font-size: var(--text-sm);
	}
	.md :global(a.n-card) {
		display: flex;
		gap: var(--space-3);
		align-items: stretch;
		max-width: 560px;
		margin: 0 0 0.8em;
		border-radius: 14px;
		overflow: hidden;
		background: var(--srow-bg);
		border: 1px solid var(--srow-line);
		color: var(--text);
		text-decoration: none;
	}
	.md :global(a.n-card img) {
		width: 132px;
		flex: none;
		object-fit: cover;
		border-radius: 0;
	}
	.md :global(a.n-card > span) {
		display: flex;
		flex-direction: column;
		gap: 2px;
		padding: var(--space-2) var(--space-3);
		min-width: 0;
		overflow-wrap: break-word;
	}
	.md :global(a.n-card small) {
		color: var(--accent-text, var(--accent));
	}
	.md :global(a.n-card > span > span) {
		font-size: var(--text-sm);
	}
	label.btn.disabled {
		opacity: 0.5;
	}
	@media print {
		/* Let the document paginate normally outside the screen-sized app panes. */
		:global(html:has([data-note-view])),
		:global(body:has([data-note-view])),
		:global(body *:has([data-note-view])) {
			display: block !important;
			position: static !important;
			height: auto !important;
			min-height: 0 !important;
			max-height: none !important;
			width: auto !important;
			overflow: visible !important;
			margin: 0 !important;
			padding: 0 !important;
			border: 0 !important;
			background: transparent !important;
			transform: none !important;
			contain: none !important;
		}
		:global(body:has([data-note-view]) > :not(:has([data-note-view]), [data-note-view])),
		:global(body :has([data-note-view]) > :not(:has([data-note-view]), [data-note-view])) {
			display: none !important;
		}
		.md[data-note-view] {
			position: static;
			width: 100%;
			max-width: none;
			padding: 0;
			color: #000;
			background: white;
		}
	}
	.agentsheet {
		height: min(70vh, 560px);
		display: flex;
		flex-direction: column;
	}
	.agentsheet :global(.na) {
		padding: 0;
	}
	.sealed {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: var(--space-2);
		margin: var(--space-6, 48px) auto;
		max-width: 28rem;
		text-align: center;
	}
	.sealed h2 {
		margin: 0;
		overflow-wrap: break-word;
	}
	.sealed p {
		margin: 0;
	}
	.linklike {
		border: 0;
		background: none;
		padding: 0;
		font: inherit;
		text-align: start;
		text-decoration: underline;
		cursor: pointer;
	}
	.lockform {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.lockform .row {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
	.lockform .row input.nf {
		flex: 1 1 12rem;
	}
	.lockform input.nf {
		min-height: var(--control-height, 40px);
		padding: 0 var(--space-3);
	}
	.reckey {
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: 1.15rem;
		letter-spacing: 0.04em;
		padding: var(--space-3);
		border-radius: 12px;
		background: var(--srow-bg);
		overflow-wrap: anywhere;
		user-select: all;
	}
	.newwrap {
		position: relative;
		display: inline-flex;
		align-items: center;
		gap: 2px;
	}
	.sortrow {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		font-size: var(--text-sm);
	}
	.tags {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.tagchip {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		min-height: 32px;
		padding: 0 10px;
		border: 0;
		border-radius: 999px;
		background: var(--srow-bg);
		color: var(--text);
		font: inherit;
		font-size: var(--text-sm);
		cursor: pointer;
	}
	.tagchip.active {
		background: color-mix(in srgb, var(--accent) 22%, transparent);
		font-weight: 600;
	}
	.tagchip small {
		font-size: 0.8em;
	}
	.trashed {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		margin: 0;
		padding: var(--space-2) var(--space-3);
		border-radius: 12px;
		background: var(--srow-bg);
	}
	.toc {
		padding: var(--space-2) var(--space-3);
		border-radius: 12px;
		background: var(--srow-bg);
		font-size: var(--text-sm);
	}
	.toc ol {
		list-style: none;
		margin: 4px 0 0;
		padding: 0;
		display: grid;
		gap: 2px;
	}
	.toc li {
		padding-left: calc(var(--lvl, 0) * 14px);
	}
	.toc a {
		color: var(--accent-text, var(--accent));
		overflow-wrap: break-word;
	}
	.md :global(a.n-wiki) {
		text-decoration: underline dotted;
	}
	.md :global(a.n-tag) {
		text-decoration: none;
		padding: 0 4px;
		border-radius: 6px;
		background: color-mix(in srgb, var(--accent) 14%, transparent);
	}
	.tgrid {
		display: grid;
		grid-template-columns: repeat(var(--cols), minmax(7rem, 1fr));
		gap: 4px;
		overflow-x: auto;
		max-height: 50vh;
	}
	.tgrid input.head {
		font-weight: 600;
	}
	.tactions {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
		margin-top: var(--space-2);
	}
	.rail {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 4px;
		padding: var(--space-2) 0;
	}
	.rentry {
		position: relative;
		display: grid;
		place-items: center;
		width: 40px;
		height: 40px;
		border: 0;
		border-radius: 10px;
		background: none;
		color: var(--text);
		cursor: pointer;
	}
	.rentry:hover,
	.rentry:focus-visible {
		background: color-mix(in srgb, var(--text) 10%, transparent);
	}
	.rentry.current {
		background: color-mix(in srgb, var(--accent) 20%, transparent);
		box-shadow: inset 3px 0 0 var(--accent);
	}
	.rname {
		position: absolute;
		right: 3px;
		bottom: 2px;
		font-size: 10px;
		font-weight: 700;
		line-height: 1;
	}
	.sfoot {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		min-height: 36px;
		padding: 0 var(--space-2);
		border: 0;
		border-radius: 8px;
		background: none;
		color: var(--text);
		font: inherit;
		font-size: var(--text-sm);
		cursor: pointer;
	}
	.sfoot:hover,
	.sfoot:focus-visible {
		background: color-mix(in srgb, var(--text) 10%, transparent);
	}
	.notes-display {
		display: grid;
		gap: var(--space-3);
		margin: 0 0 var(--space-3);
		padding: 0 0 var(--space-3);
		min-width: 0;
		border: 0;
		border-bottom: 1px solid var(--srow-line);
	}
	.notes-display legend {
		padding: 0 0 var(--space-2);
		font-weight: 600;
	}
	.display-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
		flex-wrap: wrap;
	}
	.display-slider {
		display: grid;
		gap: 2px;
	}
	.display-slider input {
		width: 100%;
		margin: 0;
		min-height: 44px;
		accent-color: var(--accent);
	}
	.display-row select.nf {
		min-height: 44px;
	}
	.setting {
		display: flex;
		align-items: flex-start;
		gap: var(--space-3);
		cursor: pointer;
	}
	.setting input {
		width: 20px;
		height: 20px;
		margin-top: 2px;
		accent-color: var(--accent);
	}
	.setting span {
		display: flex;
		flex-direction: column;
		gap: 2px;
	}
	.setting small {
		font-size: var(--text-sm);
	}
	.vlist {
		max-height: 50vh;
		overflow-y: auto;
	}
	.vtext {
		max-height: 50vh;
		overflow: auto;
		margin: 0;
		padding: var(--space-3);
		border-radius: 10px;
		background: color-mix(in srgb, var(--text) 8%, transparent);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: 0.9em;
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
	/* The editor grows with its text (grow() and field-sizing): the note
	   scrolls as a whole, as far down as it goes (owner: "endlos nach unten"). */
	.editor {
		width: 100%;
		min-height: max(50vh, 320px);
		flex: 0 0 auto;
		padding: var(--space-2) 0;
		border: 0;
		background: transparent;
		color: var(--text);
		resize: none;
		overflow: hidden;
		field-sizing: content;
		line-height: 1.6;
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: var(--text-md, 1rem);
		outline: none;
	}
	.editor::placeholder {
		color: var(--text);
		opacity: 0.6;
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
		color: var(--text);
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
	:global(.levels) .ic {
		width: 40px;
		height: 40px;
	}
	/* The note keeps a quiet writing surface even over a vivid desktop wallpaper. */
	:global(.notes .n-content) {
		background: var(--surface);
	}
	:global(.notes.wide) {
		border-radius: 18px;
		overflow: hidden;
	}
	.ncontent {
		padding: clamp(14px, 2vw, 28px);
	}
	.nside,
	.nlist {
		gap: 12px;
	}
	.group {
		border-radius: 17px;
	}
	.rows {
		gap: 4px;
	}
	.note-entry {
		display: flex;
		align-items: center;
		position: relative;
		border-radius: 15px;
	}
	.note-entry:has(.nrow.active) {
		background: color-mix(in srgb, var(--accent) 16%, transparent);
	}
	.note-entry .nrow {
		flex: 1;
		min-width: 0;
		border-radius: 15px;
		padding: 11px 10px;
	}
	.note-entry .nrow.active {
		background: transparent;
	}
	.entry-more {
		flex: none;
		margin-right: 3px;
	}
	@media (hover: hover) {
		.note-entry:not(:hover):not(:focus-within) .entry-more {
			opacity: 0;
		}
	}
	.nline {
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		overflow: hidden;
	}
	.sections {
		display: flex;
		gap: 4px;
		overflow-x: auto;
		min-width: 0;
		max-width: 100%;
		padding: 3px 2px 5px;
		scrollbar-width: thin;
		overscroll-behavior-x: contain;
	}
	.sections:empty {
		display: none;
	}
	.sections button {
		flex: none;
		max-width: 100%;
		overflow-wrap: anywhere;
		border: 1px solid var(--border);
		border-radius: 12px;
		background: var(--chip);
		color: var(--text);
		font: inherit;
		font-size: var(--text-sm);
		padding: 4px 11px;
		min-height: 32px;
		cursor: pointer;
	}
	.sections button[aria-current='page'] {
		border-color: var(--accent);
		color: var(--accent-text, var(--accent));
		font-weight: 650;
		background: var(--surface);
	}
	.sections .add-section {
		display: flex;
		gap: 5px;
		align-items: center;
		justify-content: center;
	}
	@media (pointer: coarse), (max-width: 619px) {
		.sections button {
			min-height: 44px;
			min-width: 44px;
		}
	}
	.find-row {
		display: flex;
		align-items: center;
		gap: 6px;
	}
	.find-row .search {
		flex: 1;
		min-width: 0;
		border-radius: 13px;
	}
	.find-row .sortrow {
		position: relative;
		display: grid;
		place-items: center;
		width: 44px;
		height: 44px;
		flex: none;
		border-radius: 12px;
		background: var(--srow-bg);
	}
	.sortrow:focus-within {
		outline: 2px solid var(--accent);
	}
	.tb {
		border-radius: 14px;
		background: var(--srow-bg);
		padding: 4px;
		border: 0;
	}
	.tb .ic {
		border-radius: 10px;
	}
	.tb-save .btn {
		border-radius: 12px;
	}
	.menu.action-items {
		position: static;
		display: grid;
		padding: 0;
		width: 100%;
		min-width: 0;
		max-width: none;
		background: none;
		box-shadow: none;
		border: 0;
		transform: none;
		backdrop-filter: none;
	}
	:global(.context-menu:has(.actions)) {
		border-radius: 18px;
	}
	.task-add {
		display: flex;
		align-items: center;
		align-self: flex-start;
		gap: 8px;
		min-height: 44px;
		padding: 0 10px;
		border: 0;
		border-radius: 12px;
		background: none;
		color: var(--accent-text, var(--accent));
		font: inherit;
		cursor: pointer;
	}
	.md :global(li.n-task) {
		position: relative;
		min-height: 46px;
		padding: 10px 47px 10px 42px;
		margin: 3px 0 3px -1.4em;
		border-radius: 13px;
		background: var(--srow-bg);
		cursor: pointer;
	}
	.md :global(li.n-task.done),
	.md :global(li.n-task.done > p) {
		text-decoration: none;
	}
	.md :global(li.n-task.done > .task-label),
	.md :global(li.n-task.done > p > .task-label) {
		text-decoration: line-through;
	}
	.md :global(.n-check) {
		position: absolute;
		inset-inline-start: 12px;
		top: 13px;
		width: 20px;
		height: 20px;
		margin: 0;
	}
	.md :global(input.n-check) {
		appearance: none;
		display: inline-grid;
		place-content: center;
		border: 1.5px solid var(--muted);
		border-radius: 50%;
		background: transparent;
	}
	.md :global(input.n-check:checked) {
		border-color: var(--accent);
		background: var(--accent);
	}
	.md :global(input.n-check:checked::after) {
		content: '';
		width: 5px;
		height: 9px;
		border: solid var(--on-accent);
		border-width: 0 2px 2px 0;
		transform: translateY(-1px) rotate(45deg);
	}
	.md :global(input.n-check:focus-visible) {
		outline: 2px solid var(--accent);
		outline-offset: 3px;
	}
	@media (forced-colors: active) {
		.md :global(input.n-check) {
			appearance: auto;
		}
		.md :global(input.n-check:checked::after) {
			content: none;
		}
	}
	.md :global(.task-more) {
		position: absolute;
		inset-inline-end: 1px;
		top: 1px;
		display: grid;
		place-items: center;
		width: 44px;
		height: 44px;
		color: var(--text);
		background: none;
		border: none;
		border-radius: 12px;
		cursor: pointer;
		font: inherit;
		font-size: 19px;
	}
	.md :global(li.n-task:has(> input:disabled)) {
		cursor: default;
	}
	.md :global(.n-code),
	.md :global(.n-card) {
		border-radius: 15px;
	}
	.md {
		max-width: 78ch;
	}
	.md :global(h1) {
		font-size: clamp(1.55rem, 2.5vw, 2.05rem);
		letter-spacing: -0.025em;
	}
	.editor:focus-visible {
		box-shadow: none;
		outline: 2px solid var(--accent);
		outline-offset: 3px;
		border-radius: 9px;
	}
	.editor {
		padding: 8px;
	}
	@media (pointer: coarse), (max-width: 619px) {
		.nside .ic,
		.ic.entry-more,
		.att .ic,
		.task-add {
			min-width: 44px;
			min-height: 44px;
		}
		.md :global(li.n-task) {
			min-height: 50px;
			padding-block: 12px;
		}
		.md :global(.n-check) {
			top: 15px;
		}
		.md :global(.task-more) {
			top: 3px;
		}
		.ic:focus-visible,
		.task-add:focus-visible {
			outline: 2px solid var(--accent);
		}
	}
	.tb.bottom {
		flex-wrap: nowrap;
		border-radius: 16px 16px 0 0;
		padding: 4px 8px calc(4px + env(safe-area-inset-bottom, 0px));
		margin-inline: calc(-1 * clamp(14px, 2vw, 28px));
		background: color-mix(in srgb, var(--surface) 96%, transparent);
	}
	.passage-action {
		position: fixed;
		z-index: 28;
		min-width: 104px;
		min-height: 44px;
		padding: 6px 12px;
		border-radius: 999px;
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 6px;
		font: inherit;
		font-size: var(--text-sm);
		font-weight: 650;
		color: var(--text);
		background: var(--menu-bg, var(--surface));
		border: 1px solid color-mix(in srgb, var(--accent) 48%, var(--border));
		box-shadow: 0 4px 16px rgb(0 0 0 / 0.15);
		-webkit-backdrop-filter: var(--menu-backdrop);
		backdrop-filter: var(--menu-backdrop);
		cursor: pointer;
	}
	.passage-action :global(svg) {
		color: var(--accent-text, var(--accent));
	}
	@media (prefers-reduced-motion: no-preference) {
		.passage-action {
			animation: passage-in 140ms ease-out both;
		}
		.sections button,
		.md :global(.n-check) {
			transition:
				background-color 120ms ease-out,
				border-color 120ms ease-out;
		}
	}
	@keyframes passage-in {
		from {
			opacity: 0;
			transform: translateY(3px);
		}
		to {
			opacity: 1;
			transform: translateY(0);
		}
	}
	.insert-ribbon {
		display: flex;
		flex: 1 1 100%;
		gap: 2px;
		flex-wrap: wrap;
		border-top: 1px solid var(--srow-line);
		padding-top: 3px;
	}
	.insert-button {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		padding: 6px 9px;
		min-height: 34px;
		border: 0;
		border-radius: 9px;
		color: var(--text);
		background: transparent;
		font: inherit;
		font-size: var(--text-sm);
		cursor: pointer;
	}
	.insert-button:hover,
	.insert-button:focus-visible {
		background: var(--srow-bg);
		color: var(--accent-text, var(--accent));
	}
	@media (pointer: coarse) {
		.insert-button {
			min-height: 44px;
		}
	}
	.tb .format-trigger {
		font-size: 1.08rem;
		font-weight: 650;
		letter-spacing: -0.045em;
	}
	.tb.bottom .tb-tools {
		flex-wrap: nowrap;
		gap: 0;
	}
	.tb.bottom .ic,
	.tb.bottom .btn {
		height: 44px;
		min-width: 44px;
	}
	.tb.condensed [data-redo],
	.tb.condensed [data-attach],
	.tb.bottom [data-agent-open],
	.tb.condensed [data-lock],
	.tb.condensed .tb-sep {
		display: none;
	}
	@media print {
		.task-add,
		.md :global(.task-more) {
			display: none;
		}
	}
	.task-footer {
		display: flex;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
	}
	.progress-count {
		font-size: var(--text-sm);
		color: var(--text);
	}

	.ncontent {
		--notes-bottom: var(--keyboard-inset, 0px);
	}
	:global(body:has([data-phone-tabs]) .phone-page) .ncontent {
		--notes-bottom: max(
			var(--keyboard-inset, 0px),
			calc(var(--phone-dock-height, 0px) + 16px + env(safe-area-inset-bottom, 0px))
		);
	}
	.tb.bottom {
		bottom: var(--notes-bottom, 0px);
	}
	:global(.notes.wide .n-list),
	:global(.notes.wide .n-content) {
		margin: 5px;
		border-radius: 18px;
		border: 1px solid var(--srow-line);
	}
	:global(.notes.wide .n-list) {
		background: var(--surface);
		margin-inline-end: 0;
	}
	:global(.notes.wide .n-side) {
		margin: 5px 0 5px 5px;
		border-radius: 17px;
		border: 1px solid var(--srow-line);
	}
	:global(body:has(.ncontent.landscape) .phone-bar) {
		height: calc(44px + env(safe-area-inset-top, 0px));
		padding-block: env(safe-area-inset-top, 0px) 0;
	}
	:global(body:has(.phone-bar) .ncontent.landscape) {
		--notes-appbar-height: calc(44px + env(safe-area-inset-top, 0px));
	}
	:global(body:has(.ncontent.landscape) .tabbar) {
		display: none;
	}
	:global(main:has(.ncontent.landscape)),
	:global(.bare main:not(.agent-app):has(.ncontent.landscape)) {
		padding: 0;
		min-height: 0;
	}
	:global(.cf.levels.notes:has(.ncontent.landscape)) {
		margin: 0;
	}
	.ncontent.landscape {
		box-sizing: border-box;
		display: grid;
		grid-template-columns: minmax(120px, 1fr) auto;
		align-content: start;
		align-items: start;
		gap: 4px 0;
		min-height: 0;
		height: calc(100dvh - var(--keyboard-inset, 0px) - var(--notes-appbar-height, 0px));
		overflow-y: auto;
		scroll-padding-block: 58px 16px;
		padding: env(safe-area-inset-top, 0px) max(14px, env(safe-area-inset-right))
			max(12px, env(safe-area-inset-bottom)) max(14px, env(safe-area-inset-left));
	}
	.ncontent.landscape > :global(*) {
		grid-column: 1 / -1;
	}
	.ncontent.landscape > .back,
	.ncontent.landscape > .tb {
		position: sticky;
		top: 0;
		z-index: 2;
		grid-row: 1;
		align-self: stretch;
		min-height: 46px;
		margin: 0;
		padding: 1px 0;
		border: 0;
		border-bottom: 1px solid var(--srow-line);
		border-radius: 0;
		background: var(--surface);
	}
	.ncontent.landscape > .back {
		grid-column: 1;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.ncontent.landscape > .tb {
		grid-column: 2;
		justify-content: end;
		bottom: auto;
		order: 0;
	}
	.landscape .fold-outline {
		padding-block: 0;
	}
	.landscape .fold-outline summary {
		min-height: 44px;
		align-content: center;
		cursor: pointer;
		padding-block: 8px;
	}
	.landscape .md {
		max-width: none;
	}
	.landscape .md :global(h1:first-child) {
		margin-top: 0.2em;
	}
</style>
