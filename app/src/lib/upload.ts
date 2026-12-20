import { resolveAdmin } from './admin';
import { buildUrl, get, sUrl, type QueryParams } from './api';

export type ParentRef = {
	type: string;
	index: number;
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
	owner?: ParentRef | string;
	url?: string;
};

export type ListQuery = {
	of?: string;
	pp?: boolean;
	p?: boolean;
	pr?: boolean;
	mine?: boolean;
	limit?: number;
	offset?: number;
};

export type ListResponse = {
	items?: Metadata[];
	filter?: Record<string, unknown>;
};

export type UploadResponse = {
	items?: Metadata[];
	errors?: string[];
};

export type UploadOptions = {
	of?: string;
	pr?: boolean;
	mine?: boolean;
	admin?: boolean;
	maxAttempts?: number;
};

export const IMG_EXTS = new Set(['.png', '.jpg', '.jpeg', '.webp']);

export function view(id: string): string {
	return `${sUrl}/view?id=${encodeURIComponent(id)}`;
}

export function cardUrl(item: Pick<Metadata, 'id' | 'url'>): string {
	return item.url || view(item.id);
}

export function isImage(ext: string): boolean {
	return IMG_EXTS.has((ext || '').toLowerCase());
}

export async function list(query: ListQuery = {}, admin = false): Promise<Metadata[]> {
	const params: QueryParams = {
		limit: query.limit ?? 24,
		offset: query.offset ?? 0
	};
	if (query.of) params.of = query.of;
	if (query.pp) params.pp = '1';
	if (query.p) params.p = '1';
	if (query.pr) params.pr = '1';
	if (query.mine) params.mine = '1';

	const res = await get<ListResponse, QueryParams>('/list', params, admin);
	if (!res.success) {
		throw new Error(res.error ?? res.message ?? `list failed (${res.status})`);
	}
	return res.data?.items ?? [];
}

export async function upload(
	files: FileList | File[],
	opts: UploadOptions = {}
): Promise<Metadata[]> {
	const listFiles = Array.from(files);
	if (!listFiles.length) return [];

	const form = new FormData();
	for (const file of listFiles) {
		form.append('files', file, file.name);
	}

	const maxAttempts = opts.maxAttempts ?? 3;
	let lastErr: unknown;

	for (let attempt = 1; attempt <= maxAttempts; attempt++) {
		const params: QueryParams = {};
		if (opts.of) params.of = opts.of;
		if (opts.pr) params.pr = '1';
		if (opts.mine) params.mine = '1';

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
