// T-Kalender and Kontakte: how an address of GET /account/devices/setup is
// described to the person – its kind and the hints the NAS gives for it.
// Shared by the iPhone page (IphoneSetup) and "Handy und Tablet"; kept out
// of devices.ts so that file stays free of the translations.
import { t, type MessageKey } from '#lib/i18n/index.svelte.ts';
import type { SetupAddress } from './devices.ts';

const KIND_TEXT: Record<SetupAddress['kind'], MessageKey> = {
	domain: 'iphone.server.domain',
	tailscale: 'iphone.server.tailscale',
	lan: 'iphone.server.lan',
	ddns: 'iphone.server.ddns',
	netbird: 'iphone.server.netbird',
};
const HINTS: Record<string, MessageKey> = {
	tailscaleApp: 'iphone.hint.tailscaleApp',
	netbirdApp: 'iphone.hint.netbirdApp',
	homeOnly: 'iphone.hint.homeOnly',
	selfSignedOnce: 'iphone.hint.selfSignedOnce',
};

/** The kind of an address and its hints, as one text. */
export function describeAddress(a: SetupAddress): string {
	const parts = [t(KIND_TEXT[a.kind])];
	if (a.kind === 'tailscale' && a.certificate === 'valid') parts.push(t('iphone.hint.validCert'));
	for (const h of a.hints) if (HINTS[h]) parts.push(t(HINTS[h]));
	return parts.join(' ');
}
