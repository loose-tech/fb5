const OPENSSH_MAGIC = 'openssh-key-v1\0';

export const STORAGE_KEY = 'fb5_dev_admin_privkey';
interface AdminReq {
	sig: string
	nonce: string
}
const ED25519_PKCS8_PREFIX = new Uint8Array([
	0x30, 0x2e, 0x02, 0x01, 0x00, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x04, 0x22, 0x04, 0x20
]);

export function decodeB64(b64: string): Uint8Array {
	const clean = b64.replace(/[^A-Za-z0-9+/=]/g, '');
	if (!clean || clean.length % 4 === 1) {
		throw new Error('invalid base64 length or characters');
	}
	// Pad if needed when pasting partial/unpadded base64
	const padded = clean.length % 4 === 0 ? clean : clean + '='.repeat(4 - (clean.length % 4));
	let bin: string;
	try {
		bin = atob(padded);
	} catch {
		throw new Error('atob failed on base64 input');
	}
	const out = new Uint8Array(bin.length);
	for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
	return out;
}

export function encodeB64(bytes: Uint8Array): string {
	let bin = '';
	for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
	return btoa(bin);
}

function readUint32(buf: Uint8Array, off: number): [number, number] {
	const view = new DataView(buf.buffer, buf.byteOffset, buf.byteLength);
	return [view.getUint32(off, false), off + 4];
}

function readStr(buf: Uint8Array, off: number): [string, number] {
	const [len, next] = readUint32(buf, off);
	const s = new TextDecoder().decode(buf.subarray(next, next + len));
	return [s, next + len];
}

function readBytes(buf: Uint8Array, off: number): [Uint8Array, number] {
	const [len, next] = readUint32(buf, off);
	return [buf.subarray(next, next + len), next + len];
}

function hasOpenSshMagic(bytes: Uint8Array): boolean {
	const magic = new TextEncoder().encode(OPENSSH_MAGIC);
	if (bytes.length < magic.length) return false;
	for (let i = 0; i < magic.length; i++) {
		if (bytes[i] !== magic[i]) return false;
	}
	return true;
}

export function parseOpenSshEd25519Seed(raw: Uint8Array): Uint8Array {
	let off = new TextEncoder().encode(OPENSSH_MAGIC).length;
	let cipherName: string;
	let kdfName: string;
	[cipherName, off] = readStr(raw, off);
	[kdfName, off] = readStr(raw, off);
	[, off] = readBytes(raw, off); // kdf options

	if (cipherName !== 'none' || kdfName !== 'none') {
		throw new Error('encrypted openssh key is not supported');
	}

	const [numKeys, afterCount] = readUint32(raw, off);
	off = afterCount;
	if (numKeys < 1) throw new Error('no keys in openssh blob');

	[, off] = readBytes(raw, off); // public key blob
	const [privBlob] = readBytes(raw, off);

	let pOff = 0;
	const [check1, n1] = readUint32(privBlob, pOff);
	const [check2, n2] = readUint32(privBlob, n1);
	pOff = n2;
	if (check1 !== check2) {
		throw new Error('openssh private key checksum mismatch');
	}

	const [keyType, afterType] = readStr(privBlob, pOff);
	pOff = afterType;
	if (keyType !== 'ssh-ed25519') {
		throw new Error(`expected ssh-ed25519 key, got ${keyType}`);
	}

	[, pOff] = readBytes(privBlob, pOff); // pubkey (32B)
	const [privKeyAndPub] = readBytes(privBlob, pOff); // 64B (32B seed + 32B pub)
	if (privKeyAndPub.length < 32) {
		throw new Error('invalid ed25519 seed length');
	}

	const seed = new Uint8Array(32);
	seed.set(privKeyAndPub.subarray(0, 32));
	return seed;
}

export function extractEd25519Seed(input: string): Uint8Array {
	const trimmed = input.trim();

	if (trimmed.startsWith('ssh-')) {
		throw new Error('that is an ssh public key—paste the private key or 32/64-byte base64 seed');
	}

	if (trimmed.includes('ENCRYPTED')) {
		throw new Error('passphrase-encrypted openssh keys are not supported in browser');
	}

	const stripped = trimmed
		.replace(/-----BEGIN OPENSSH PRIVATE KEY-----/g, '')
		.replace(/-----END OPENSSH PRIVATE KEY-----/g, '');
	const raw = decodeB64(stripped);

	if (hasOpenSshMagic(raw)) {
		return parseOpenSshEd25519Seed(raw);
	}

	if (raw.length !== 32 && raw.length !== 64) {
		throw new Error('key must be 32/64-byte base64 or an unencrypted ssh-ed25519 private key');
	}

	const seed = new Uint8Array(32);
	seed.set(raw.subarray(0, 32));
	return seed;
}

export function seedToPkcs8(seed32: Uint8Array): Uint8Array {
	if (seed32.length !== 32) {
		throw new Error(`expected 32-byte seed, got ${seed32.length}`);
	}
	const out = new Uint8Array(ED25519_PKCS8_PREFIX.length + 32);
	out.set(ED25519_PKCS8_PREFIX, 0);
	out.set(seed32, ED25519_PKCS8_PREFIX.length);
	return out;
}

export async function signNonce(keyInput: string, nonce: string): Promise<string> {
	const seed = extractEd25519Seed(keyInput);
	const pkcs8 = seedToPkcs8(seed);
	const cryptoKey = await crypto.subtle.importKey('pkcs8', pkcs8 as any, { name: 'Ed25519' }, false, [
		'sign'
	]);
	const sig = await crypto.subtle.sign('Ed25519', cryptoKey, new TextEncoder().encode(nonce));
	return encodeB64(new Uint8Array(sig));
}


export interface AdminSig {
	nonce: string
	sig: string
}
export function resolveAdmin(): Promise<AdminSig> {
	const key = localStorage.getItem(STORAGE_KEY)?.trim() ?? ""
	if (!key) {
		return Promise.reject(new Error('paste your key first'));
	}
	const nonce = crypto.randomUUID();
	return signNonce(key, nonce).then((sig) => ({ nonce, sig }));
}
