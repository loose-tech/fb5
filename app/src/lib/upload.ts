import { resolveAdmin } from './admin';
import { buildUrl, get, sUrl, type QueryParams } from './api';

export type OwnerRef = string | Record<string, unknown>;

export type Filter = {
	protected?: boolean;
	public?: boolean;
	all?: boolean; // maps to pp=1 in FilterH
	mine?: boolean;
	user?: string;
	of?: string;
	offset?: number;
	limit?: number;
};

export type Metadata = {
	id: string;
	ext: string;
	originalName: string;
	index: number;
	group: string;
	crt: string;
	blob: string;
	protected: boolean;
	user?: string;
	owner?: OwnerRef;
	url?: string;
};

export type ListResponse = {
	items?: Metadata[];
	filter?: Filter;
};

export type UploadResponse = {
	items?: Metadata[];
	errors?: string[];
};

export type UploadOptions = {
	admin?: boolean;
};

export const IMG_EXTS = new Set(['.png', '.jpg', '.jpeg', '.webp']);

export function view(id: string): string {
	return `${sUrl}/view?id=${encodeURIComponent(id)}`;
}

export function cardUrl(item: Pick<Metadata, 'id' | 'url'>): string {
	return item.url || view(item.id);
}


/**
 * Encodes Filter into the exact query params expected by Gin's FilterH:
 * - all -> pp=1 (Public=true, Protected=true)
 * - otherwise -> p=1 (Public) and/or pr=1 (Protected)
 * - mine -> mine=1 (requires session cookie)
 * - of, limit, offset
 */
function filterToParams(filter: Filter = {}): QueryParams {
	const params: QueryParams = {};

	if (filter.of?.trim()) params.of = filter.of.trim();
	if (filter.mine) params.mine = '1';

	if (filter.all) {
		params.pp = '1';
	} else {
		if (filter.public) params.p = '1';
		if (filter.protected) params.pr = '1';
	}

	if (typeof filter.limit === 'number') params.limit = filter.limit;
	if (typeof filter.offset === 'number') params.offset = filter.offset;

	return params;
}

export async function list(filter: Filter = {}, admin = false): Promise<Metadata[]> {
	const params = filterToParams({
		limit: 24,
		offset: 0,
		...filter
	});

	const res = await get<ListResponse, QueryParams>('/list', params, admin);
	if (!res.success) {
		throw new Error(res.error ?? res.message ?? `list failed (${res.status})`);
	}
	return res.data?.items ?? [];
}

export async function upload(
	files: FileList | File[],
	conf: Filter = {},
	attempts = 1,
	opts: UploadOptions = {}
): Promise<Metadata[]> {
	const listFiles = Array.from(files);
	if (!listFiles.length) return [];

	const form = new FormData();
	for (const file of listFiles) {
		form.append('files', file, file.name);
	}

	// Default to public when neither protected nor all is explicitly requested.
	const effectiveConf: Filter = {
		...conf,
		public: conf.all ? true : conf.public ?? !conf.protected
	};

	const maxAttempts = Math.max(1, attempts);
	let lastErr: unknown;

	for (let attempt = 1; attempt <= maxAttempts; attempt++) {
		const params = filterToParams(effectiveConf);

		if (opts.admin) {
			const sig = await resolveAdmin();
			params.sig = sig.sig;
			params.nonce = sig.nonce;
		}

		const endpoint = buildUrl('/upload', params);

		try {
			const res = await fetch(endpoint, {
				method: 'POST',
				credentials: 'include',
				body: form
			});
			const body = (await res.json().catch(() => null)) as {
				success?: boolean;
				error?: string;
				message?: string;
				data?: UploadResponse;
				items?: Metadata[];
			} | null;

			if (res.ok && body?.success !== false) {
				return body?.data?.items ?? body?.items ?? [];
			}

			lastErr = new Error(body?.error ?? body?.message ?? `upload failed (${res.status})`);
			if (res.status >= 400 && res.status < 500) break;
		} catch (err) {
			lastErr = err;
		}

		if (attempt < maxAttempts) {
			await new Promise((r) => setTimeout(r, 250 * 2 ** (attempt - 1)));
		}
	}

	throw lastErr instanceof Error ? lastErr : new Error('upload failed');
}

export function isImage(ext: string): boolean {
	const normalized = (ext || '').toLowerCase();
	const withDot = normalized.startsWith('.') ? normalized : `.${normalized}`;
	return IMG_EXTS.has(withDot);
}
