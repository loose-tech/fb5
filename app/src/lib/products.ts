export type PaymentStatus = "pending" | "approved" | "canceled";

export interface Product {
	sku: string;
	id: string;
	name: string;
	description: string | null;
	price: string;
	commission: number;
	variants: string[];
	crt: string | Date;
	up: string | Date | null;
}

export interface ProductDisplay extends Product {
	priceStr: string;
	sold: number;
}

export interface Payment {
	id: string;
	status: PaymentStatus | string;
	proof: string;
	canceledReason: string;
}

export interface Order extends Payment {
	user: string;
	sku: string;
	claimed: string;
	commission: number;
	price: string;
	crt: string | Date;
	up: string | Date | null;
}

export interface OrderWCtx extends Order {
	ctx?: unknown;
}



import { get, post } from '#lib/api.ts';

export interface NewProductBasic {
	sku: string;
	name: string;
	description: string;
	price: string;
	commission: number;
}

export interface ProductMediaDraft {
	variants: string[];
	variantInput: string;
	files: File[];
	previews: string[];
}

export interface ProductWizardState {
	step: 'basic' | 'media' | 'done';
	basic: NewProductBasic;
	createdId: string;
	media: ProductMediaDraft;
	saving: boolean;
	error: string;
}

export interface ProductUpdateParams {
	id: string;
	sku: string;
	name: string;
	description: string;
	price: string;
	commission: number;
}

export const INITIAL_PRODUCTS: readonly Product[] = [
	{
		sku: 'SKU-SHIRT-001',
		id: 'prod-101',
		name: 'Heavyweight Box Tee',
		description: '280gsm combed cotton',
		price: '850.0000',
		commission: 15,
		variants: ['S', 'M', 'L', 'XL'],
		crt: '2026-12-01T08:00:00.000Z',
		up: null
	},
	{
		sku: 'SKU-BAG-002',
		id: 'prod-102',
		name: 'Canvas Messenger Bag',
		description: 'Water-resistant daily carry',
		price: '1650.0000',
		commission: 20,
		variants: ['Charcoal', 'Olive'],
		crt: '2026-12-03T10:30:00.000Z',
		up: '2026-12-10T14:15:00.000Z'
	},
	{
		sku: 'SKU-CAP-003',
		id: 'prod-103',
		name: 'Corduroy Dad Cap',
		description: 'Adjustable strap',
		price: '520.0000',
		commission: 10,
		variants: ['Black', 'Sand'],
		crt: '2026-12-05T12:00:00.000Z',
		up: null
	}
];

export function cloneInitialProducts(): Product[] {
	return INITIAL_PRODUCTS.map((p) => ({ ...p, variants: [...p.variants] }));
}

export function createWizardState(): ProductWizardState {
	return {
		step: 'basic',
		basic: {
			sku: '',
			name: '',
			description: '',
			price: '',
			commission: 0
		},
		createdId: '',
		media: {
			variants: [],
			variantInput: '',
			files: [],
			previews: []
		},
		saving: false,
		error: ''
	};
}

export function toEditForm(p: Product): ProductUpdateParams {
	return {
		id: p.id,
		sku: p.sku,
		name: p.name,
		description: p.description ?? '',
		price: p.price,
		commission: p.commission
	};
}

export async function upload(files: File[]): Promise<string[]> {
	// Stub: wire to S3 escrow / CDN upload when ready
	return files.map((f) => URL.createObjectURL(f));
}

export function createProductBasic(basic: NewProductBasic) {
	const payload: NewProductBasic = {
		sku: basic.sku.trim() || `SKU-${crypto.randomUUID().slice(0, 8).toUpperCase()}`,
		name: basic.name.trim(),
		description: basic.description.trim(),
		price: basic.price.trim(),
		commission: Number(basic.commission) || 0
	};
	return post<Product, NewProductBasic>('/products/new', payload, true).then((res) => ({
		res,
		payload
	}));
}

export function updateProductQuery(params: Record<string, string | number>) {
	return get<Product, Record<string, string | number>>('/products/update', params);
}
