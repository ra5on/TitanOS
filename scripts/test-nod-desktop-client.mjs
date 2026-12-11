// 2.02: connects like Nod's desktop app does after "Connect to a server"
// (n8n-io/nod tag nod-v0.10.13, desktop/main/settings.mjs serverOrigin and
// serverToken, desktop/main/main.mjs checkRemoteConnection,
// desktop/main/system-certificates.mjs trustSystemCertificates): Node's own
// fetch (undici), redirect "manual", 10 s, the system's certificates added
// to Node's default ones. Run with Node 24 like Electron 45.5 (Node
// 24.22.3):
//
//   node scripts/test-nod-desktop-client.mjs https://<IP>:8753 <key> ca.pem
//
// First without the authority (what the app says before ca.cer is in
// Windows' store), then with it, as trustSystemCertificates does once it is
// there. Fails unless the second check passes.
import { readFileSync } from "node:fs";
import { getCACertificates, setDefaultCACertificates } from "node:tls";

const [base, key, caFile] = process.argv.slice(2);

// desktop/main/settings.mjs, unchanged.
function serverOrigin(value) {
  try {
    if (typeof value !== "string" || value.length > 2048) throw new Error();
    const url = new URL(value.trim());
    if (
      (url.protocol !== "https:" &&
        !(url.protocol === "http:" && ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname))) ||
      url.username ||
      url.password ||
      url.pathname !== "/" ||
      url.search ||
      url.hash
    )
      throw new Error();
    return url.origin;
  } catch {
    throw new Error("Enter an HTTPS server address, or a localhost address for an SSH tunnel.");
  }
}
function serverToken(value) {
  const token = typeof value === "string" ? value.trim() : "";
  if (!/^[A-Za-z0-9_-]{43,}$/.test(token)) throw new Error("Enter the authentication token configured on your server.");
  return token;
}

// desktop/main/main.mjs checkRemoteConnection, without the analytics part.
async function checkRemoteConnection(connection) {
  const url = serverOrigin(connection.url);
  const token = serverToken(connection.token);
  let response;
  try {
    response = await fetch(`${url}/api/session`, {
      headers: { Authorization: `Bearer ${token}` },
      redirect: "manual",
      signal: AbortSignal.timeout(10000),
    });
  } catch (error) {
    if (error?.name === "TimeoutError")
      throw new Error("Could not reach your server: no answer in 10 seconds. Check the address and that the server is running.");
    const code = [error?.cause?.code, error?.code].find(
      (value) => typeof value === "string" && /^[A-Z][A-Z0-9_]{1,63}$/.test(value),
    );
    throw new Error(`Could not reach your server${code ? ` (${code})` : ""}. Check its address and HTTPS certificate.`);
  }
  if (!response.ok) {
    await response.body?.cancel().catch(() => {});
    throw new Error(
      response.status === 401 || response.status === 403
        ? "Your server rejected this token. Check its address and authentication token."
        : `This address did not respond as a Nod server (HTTP ${response.status}).`,
    );
  }
  let account;
  try {
    account = await response.json();
  } catch {}
  if (
    !account ||
    typeof account.user?.id !== "string" ||
    !account.user.id ||
    account.user.id.length > 200 ||
    typeof account.settings?.onboardingCompleted !== "boolean"
  )
    throw new Error("This address did not respond as a Nod server.");
  return { url, owner: account.user.id };
}

console.log(`Node ${process.version}, address ${base}`);
let before;
try {
  await checkRemoteConnection({ url: base, token: key });
  before = "connected (the authority was trusted already)";
} catch (e) {
  before = e.message;
}
console.log(`without ca.cer: ${before}`);
// trustSystemCertificates with ca.cer in the system's store.
setDefaultCACertificates([...new Set([...getCACertificates("default"), readFileSync(caFile, "utf8")])]);
const wrong = await checkRemoteConnection({ url: base, token: "x".repeat(43) }).then(
  () => "connected",
  (e) => e.message,
);
console.log(`with ca.cer, wrong key: ${wrong}`);
const ok = await checkRemoteConnection({ url: base, token: key });
console.log(`with ca.cer: connected, user ${ok.owner} at ${ok.url}`);
if (!/^Could not reach your server \(/.test(before) || !/rejected this token/.test(wrong)) {
  console.error("unexpected answers");
  process.exit(1);
}
