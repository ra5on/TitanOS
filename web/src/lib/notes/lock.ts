// 1.62 (PLAN §147): locked notes, encrypted in the browser (WebCrypto).
//
// The account has one note key (AES-256-GCM, random). It is wrapped once
// per way to unlock and the wraps lie on the NAS (lock.json):
//   pin, password: PBKDF2-SHA256 (600 000 rounds) of the secret with the
//                  salt and the pepper of this NAS (/config, not on the volume)
//   passkey:       HKDF-SHA256 of the passkey's PRF output (per credential)
//   recovery:      PBKDF2-SHA256 of the recovery key (24 characters,
//                  ~120 bits) – without the pepper, so it also opens on a
//                  new NAS after a lost stick
// A note's text is "titanos-locked-note:v1\n{v,iv,ct}" (AES-GCM, random
// 96-bit IV, the note id as additional data: it cannot be moved into
// another note). An attachment is IV ‖ ciphertext with the note id as
// additional data. Neither the PIN, the password, the recovery key nor
// the note key ever leave the browser.
import { api } from '../api.ts';

export const LOCKED_PREFIX = 'titanos-locked-note:v1\n';
const PBKDF2_ROUNDS = 600_000;
const RECOVERY_ROUNDS = 100_000;
const enc = new TextEncoder();
const dec = new TextDecoder();

export type WrapKind = 'pin' | 'password' | 'passkey' | 'recovery';
export type Wrap = {
	kind: WrapKind;
	salt: string;
	iter?: number;
	iv: string;
	ct: string;
	/** passkey: the credential id (base64url) and the PRF salt */
	cred?: string;
	prf?: string;
	name?: string;
};
/** kid: the id of the note key (the NAS pins it: a second setup never replaces it). */
export type Keyring = { v: 1; kid: string; wraps: Wrap[] };

/** Locked notes need WebCrypto: HTTPS (or localhost). */
export function lockPossible(): boolean {
	return typeof window !== 'undefined' && window.isSecureContext && !!globalThis.crypto?.subtle;
}

export const b64 = (b: ArrayBuffer | Uint8Array) => {
	const u = b instanceof Uint8Array ? b : new Uint8Array(b);
	let s = '';
	for (const x of u) s += String.fromCharCode(x);
	return btoa(s);
};
export const unb64 = (s: string): Uint8Array<ArrayBuffer> => {
	const bin = atob(s);
	const out = new Uint8Array(new ArrayBuffer(bin.length));
	for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
	return out;
};
const b64url = (b: ArrayBuffer | Uint8Array) =>
	b64(b).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
const unb64url = (s: string) =>
	unb64(s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (s.length % 4)) % 4));
const random = (n: number) => crypto.getRandomValues(new Uint8Array(new ArrayBuffer(n)));

async function pbkdf2(
	secret: string,
	salt: Uint8Array<ArrayBuffer>,
	rounds: number,
): Promise<CryptoKey> {
	const base = await crypto.subtle.importKey('raw', enc.encode(secret), 'PBKDF2', false, [
		'deriveKey',
	]);
	return crypto.subtle.deriveKey(
		{ name: 'PBKDF2', hash: 'SHA-256', salt, iterations: rounds },
		base,
		{ name: 'AES-GCM', length: 256 },
		false,
		['encrypt', 'decrypt'],
	);
}

async function hkdf(material: ArrayBuffer, salt: Uint8Array<ArrayBuffer>): Promise<CryptoKey> {
	const base = await crypto.subtle.importKey('raw', material, 'HKDF', false, ['deriveKey']);
	return crypto.subtle.deriveKey(
		{ name: 'HKDF', hash: 'SHA-256', salt, info: enc.encode('titanos-notes-lock') },
		base,
		{ name: 'AES-GCM', length: 256 },
		false,
		['encrypt', 'decrypt'],
	);
}

const withPepper = (salt: Uint8Array<ArrayBuffer>, pepper: string) => {
	const p = unb64(pepper);
	const out = new Uint8Array(new ArrayBuffer(salt.length + p.length));
	out.set(salt);
	out.set(p, salt.length);
	return out;
};

/** The key-encrypting key of a wrap from its secret. */
async function kek(
	kind: WrapKind,
	secret: string | ArrayBuffer,
	salt: Uint8Array<ArrayBuffer>,
	pepper: string,
	iter?: number,
) {
	if (kind === 'passkey') return hkdf(secret as ArrayBuffer, salt);
	if (kind === 'recovery')
		return pbkdf2(normalizeRecovery(secret as string), salt, iter ?? RECOVERY_ROUNDS);
	return pbkdf2(secret as string, withPepper(salt, pepper), iter ?? PBKDF2_ROUNDS);
}

/** A new note key (raw bytes; kept only in memory). */
export const newNoteKey = () => random(32);

export async function wrapKey(
	noteKey: Uint8Array<ArrayBuffer>,
	kind: WrapKind,
	secret: string | ArrayBuffer,
	pepper: string,
	extra: Partial<Wrap> = {},
): Promise<Wrap> {
	const salt = random(16);
	const iv = random(12);
	const iter =
		kind === 'passkey' ? undefined : kind === 'recovery' ? RECOVERY_ROUNDS : PBKDF2_ROUNDS;
	const k = await kek(kind, secret, salt, pepper, iter);
	const ct = await crypto.subtle.encrypt(
		{ name: 'AES-GCM', iv, additionalData: enc.encode('titanos-notes-key:' + kind) },
		k,
		noteKey,
	);
	return { kind, salt: b64(salt), iter, iv: b64(iv), ct: b64(ct), ...extra };
}

/** The note key from one wrap, or null when the secret is wrong. */
export async function unwrapKey(
	w: Wrap,
	secret: string | ArrayBuffer,
	pepper: string,
): Promise<Uint8Array<ArrayBuffer> | null> {
	try {
		const k = await kek(w.kind, secret, unb64(w.salt), pepper, w.iter);
		const raw = await crypto.subtle.decrypt(
			{
				name: 'AES-GCM',
				iv: unb64(w.iv),
				additionalData: enc.encode('titanos-notes-key:' + w.kind),
			},
			k,
			unb64(w.ct),
		);
		return new Uint8Array(raw) as Uint8Array<ArrayBuffer>;
	} catch {
		return null;
	}
}

const aesKey = (raw: Uint8Array<ArrayBuffer>) =>
	crypto.subtle.importKey('raw', raw, 'AES-GCM', false, ['encrypt', 'decrypt']);

export function isEnvelope(text: string | undefined): boolean {
	return !!text && text.startsWith(LOCKED_PREFIX);
}

/** The id of a note key: base64url of the first 9 bytes of its SHA-256. */
export async function keyID(noteKey: Uint8Array<ArrayBuffer>): Promise<string> {
	const h = new Uint8Array(await crypto.subtle.digest('SHA-256', noteKey));
	return b64url(h.slice(0, 9));
}

export async function encryptText(
	noteKey: Uint8Array<ArrayBuffer>,
	noteID: string,
	text: string,
): Promise<string> {
	const iv = random(12);
	const ct = await crypto.subtle.encrypt(
		{ name: 'AES-GCM', iv, additionalData: enc.encode(noteID + ':v1') },
		await aesKey(noteKey),
		enc.encode(text),
	);
	return (
		LOCKED_PREFIX + JSON.stringify({ v: 1, kid: await keyID(noteKey), iv: b64(iv), ct: b64(ct) })
	);
}

/** The plain text of an envelope, or null (wrong key, another note, damaged). */
export async function decryptText(
	noteKey: Uint8Array<ArrayBuffer>,
	noteID: string,
	envelope: string,
): Promise<string | null> {
	try {
		const e = JSON.parse(envelope.slice(LOCKED_PREFIX.length)) as {
			v: number;
			iv: string;
			ct: string;
		};
		if (e.v !== 1) return null;
		const raw = await crypto.subtle.decrypt(
			{ name: 'AES-GCM', iv: unb64(e.iv), additionalData: enc.encode(noteID + ':v1') },
			await aesKey(noteKey),
			unb64(e.ct),
		);
		return dec.decode(raw);
	} catch {
		return null;
	}
}

export async function encryptBytes(
	noteKey: Uint8Array<ArrayBuffer>,
	noteID: string,
	data: ArrayBuffer,
): Promise<Blob> {
	const iv = random(12);
	const ct = await crypto.subtle.encrypt(
		{ name: 'AES-GCM', iv, additionalData: enc.encode(noteID + ':att') },
		await aesKey(noteKey),
		data,
	);
	return new Blob([iv, new Uint8Array(ct)], { type: 'application/octet-stream' });
}

export async function decryptBytes(
	noteKey: Uint8Array<ArrayBuffer>,
	noteID: string,
	data: ArrayBuffer,
): Promise<ArrayBuffer | null> {
	try {
		const u = new Uint8Array(data);
		return await crypto.subtle.decrypt(
			{ name: 'AES-GCM', iv: u.slice(0, 12), additionalData: enc.encode(noteID + ':att') },
			await aesKey(noteKey),
			u.slice(12),
		);
	} catch {
		return null;
	}
}

// ---- the recovery key: 24 characters of a base32 alphabet without 0/O/1/I ----
const ALPHABET = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789';
export function newRecoveryKey(): string {
	const bytes = random(24);
	let out = '';
	for (const b of bytes) out += ALPHABET[b % 32];
	return out.match(/.{4}/g)!.join('-');
}
export function normalizeRecovery(key: string): string {
	return key.toUpperCase().replace(/[^A-Z0-9]/g, '');
}

// ---- the keyring on the NAS ----
export async function loadKeyring(): Promise<{ keyring: Keyring | null; pepper: string }> {
	const raw = (await api.get<unknown>('/notes/lock')) as { keyring?: unknown; pepper?: unknown };
	const ring = raw?.keyring as Keyring | null;
	// A keyring this page cannot read is never replaced by a new one.
	if (ring && !(ring.v === 1 && typeof ring.kid === 'string' && Array.isArray(ring.wraps)))
		throw new Error('keyring');
	return { keyring: ring ?? null, pepper: typeof raw?.pepper === 'string' ? raw.pepper : '' };
}
export async function saveKeyring(keyring: Keyring): Promise<void> {
	await api.put('/notes/lock', { keyring });
}
/** The pepper of this NAS, made on the first setup. */
export async function ensurePepper(pepper: string): Promise<string> {
	if (pepper) return pepper;
	const raw = (await api.post<unknown>('/notes/lock/pepper')) as { pepper?: unknown };
	return typeof raw?.pepper === 'string' ? raw.pepper : '';
}

// ---- passkeys with PRF ----
const PRF_LABEL = enc.encode('titanos-notes-lock-v1');
/**
 * Asks a passkey of this site for its PRF output (salt: the wrap's own).
 * credential: the id of a wrap, or none to let the person pick one.
 * null: this browser or passkey cannot do PRF.
 */
export async function passkeyPRF(
	prfSalt: Uint8Array<ArrayBuffer>,
	credential?: string,
): Promise<{ id: string; output: ArrayBuffer } | null> {
	if (!window.PublicKeyCredential) return null;
	const salt = new Uint8Array(new ArrayBuffer(PRF_LABEL.length + prfSalt.length));
	salt.set(PRF_LABEL);
	salt.set(prfSalt, PRF_LABEL.length);
	const cred = (await navigator.credentials.get({
		publicKey: {
			challenge: random(32),
			rpId: location.hostname,
			userVerification: 'required',
			allowCredentials: credential ? [{ type: 'public-key', id: unb64url(credential) }] : [],
			extensions: { prf: { eval: { first: salt } } } as AuthenticationExtensionsClientInputs,
		},
	})) as PublicKeyCredential | null;
	if (!cred) return null;
	const results = (
		cred.getClientExtensionResults() as { prf?: { results?: { first?: ArrayBuffer } } }
	).prf?.results;
	if (!results?.first) return null;
	return { id: b64url(cred.rawId), output: results.first };
}
export const newPrfSalt = () => random(32);
