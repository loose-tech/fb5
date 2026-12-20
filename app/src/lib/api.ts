import { resolveAdmin, type AdminSig } from "./admin";

export const sUrl = import.meta.env.VITE_API_URL;

export interface ApiData<T = unknown> {
	message: string;
	data: T;
	error?: string;
	success: boolean;
}

export type APID<T = unknown> = ApiData<T>;

export type APIR<T = unknown, Req = unknown, D = T> = APID<T> & {
	req: Req;
	status: number;
	res: Response;
	data: D;
	payload: APID<T>;
};

export interface AdminSigner {
	nonce: string;
	sig: string;
}

export type QueryParams = Record<string, string | number | boolean | undefined>;

export function buildUrl(path: string, params?: QueryParams): string {
	const base = path.startsWith("http://") || path.startsWith("https://") ? path : `${sUrl}${path}`;
	const url = new URL(base);
	if (params) {
		for (const [key, value] of Object.entries(params)) {
			if (value !== undefined) {
				url.searchParams.set(key, String(value));
			}
		}
	}
	return url.toString();
}

function request<T = unknown, Req = unknown>(
	path: string,
	init: RequestInit,
	req: Req,
	admin?: boolean,
): Promise<APIR<T, Req>> {
	return new Promise(resolve => {
		var signature: AdminSig = {} as any
		function fetchNow() {
			fetch(path, { ...init, credentials: 'include' })
				.then(res =>
					res.json().then((body: APID<T>) => {
						const fallback = `something went wrong ${res.status}`
						const payload: APID<T> = {
							...body,
							message: body.message ?? fallback,
							error: body.error ?? (res.ok ? undefined : fallback),
							success: body.success ?? res.ok
						}
						resolve({ ...payload, req, status: res.status, res, payload })
					}).catch(() => {
						const fallback = `something went wrong ${res.status}`
						const payload: APID<T> = {
							message: fallback,
							data: undefined as T,
							error: fallback,
							success: false
						}
						resolve({ ...payload, req, status: res.status, res, payload })
					})
				)
				.catch((err: unknown) => {
					const fallback = err instanceof Error ? err.message : 'network error'
					const payload: APID<T> = {
						message: fallback,
						data: undefined as T,
						error: fallback,
						success: false
					}
					resolve({ ...payload, req, status: 0, res: undefined as unknown as Response, payload })
				})
		}
		if (admin) {
			resolveAdmin().then(s => {
				signature = s
				var pathstr = buildUrl(path, { "sig": signature.sig, "nonce": signature.nonce })
				path = pathstr
				fetchNow()
			}).catch(() => {
				var apir: APIR<T, Req> = { message: "invalid signature", error: "admin auth failed" } as any
				resolve(apir)
			})
		} else {
			fetchNow()
		}
	})
}

export function get<T = unknown, P extends QueryParams | undefined = undefined>(
	path: string,
	params?: P,
	admin?: boolean
): Promise<APIR<T, P>> {
	return request<T, P>(buildUrl(path, params), { method: 'GET' }, params as P, admin);
}

export function post<T = unknown, B = Record<string, unknown>>(
	path: string,
	body: B,
	admin?: boolean
): Promise<APIR<T, B>> {
	return request<T, B>(
		buildUrl(path),
		{
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify(body),
		},
		body,
		admin
	);
}

export function adminSign() {
	return get("/admin/sign", {}, true)
}
