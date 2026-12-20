import { get, post } from '#lib/api.ts';
import { list, type Metadata } from './upload';

export type Pay = 'pending' | 'approved' | 'canceled';

export interface Product {
	id: string;
	sku: string;
	name: string;
	description: string | null;
	price: string;
	commission: number;
	variants: string[];
	photos?: string[];
	crt: string | Date;
	up: string | Date | null;
}

export const INIT: readonly Product[] = [
	{
		id: 'prod-101',
		sku: 'SKU-SHIRT-001',
		name: 'Heavyweight Box Tee',
		description: '280gsm combed cotton',
		price: '850.0000',
		commission: 15,
		variants: ['S', 'M', 'L', 'XL'],
		photos: [],
		crt: '2026-12-01T08:00:00.000Z',
		up: null
	},
	{
		id: 'prod-102',
		sku: 'SKU-BAG-002',
		name: 'Canvas Messenger Bag',
		description: 'Water-resistant daily carry',
		price: '1650.0000',
		commission: 20,
		variants: ['Charcoal', 'Olive'],
		photos: [],
		crt: '2026-12-03T10:30:00.000Z',
		up: '2026-12-10T14:15:00.000Z'
	}
];

export const blank = (): Product => ({
	id: '',
	sku: '',
	name: '',
	description: '',
	price: '',
	commission: 0,
	variants: [],
	photos: [],
	crt: '',
	up: null
});

export const clone = (p: Product): Product => ({
	...p,
	variants: [...p.variants],
	photos: [...(p.photos ?? [])]
});

export function norm(raw: Partial<Product> & { p2?: string }): Product {
	return {
		id: raw.id ?? '',
		sku: raw.sku ?? '',
		name: raw.name ?? '',
		description: raw.description ?? null,
		price: String(raw.price ?? raw.p2 ?? '0'),
		commission: Number(raw.commission ?? 0),
		variants: Array.isArray(raw.variants) ? raw.variants : [],
		photos: Array.isArray(raw.photos) ? raw.photos : [],
		crt: raw.crt ?? new Date().toISOString(),
		up: raw.up ?? null
	};
}

export async function loadAll(admin = true): Promise<Product[]> {
	const res = await get<Product[] | { items?: Product[] }>('/products', undefined, admin);
	if (!res.success) throw new Error(res.error ?? `Load failed (${res.status})`);
	const rows = Array.isArray(res.data) ? res.data : (res.data?.items ?? []);
	return rows.map(norm);
}

export function createRow(p: Product) {
	const sku = p.sku.trim() || `SKU-${crypto.randomUUID().slice(0, 8).toUpperCase()}`;
	const body = {
		sku,
		name: p.name.trim(),
		description: (p.description ?? '').trim(),
		price: p.price.trim(),
		p2: p.price.trim(),
		commission: Number(p.commission) || 0
	};
	return post<Product, typeof body>('/products/new', body, true).then((res) => ({ res, body }));
}

export function saveRow(p: Product) {
	const body = {
		id: p.id,
		sku: p.sku.trim(),
		name: p.name.trim(),
		description: (p.description ?? '').trim() || null,
		price: p.price.trim(),
		commission: Number(p.commission) || 0,
		variants: [...p.variants],
		photos: [...(p.photos ?? [])]
	};
	return post<Product, typeof body>('/products/update', body, true);
}

export function loadMedia(id: string, admin = false): Promise<Metadata[]> {
	if (!id) return Promise.resolve([]);
	return list({ of: id, all: true, limit: 50 }, admin);
}
