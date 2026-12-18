import { get, post } from '#lib/api.ts';

export type PaymentStatus = 'pending' | 'approved' | 'canceled';

export interface Product {
	sku: string;
	id: string;
	name: string;
	description: string | null;
	price: string;
	commission: number;
	variants: string[];
	photos?: string[];
	crt: string | Date;
	up: string | Date | null;
}

export interface ProductDisplay extends Product {
	priceStr: string;
	sold: number;
}

export interface ProductBasic {
	sku: string;
	name: string;
	description: string;
	price: string;
	commission: number;
	p2?: string
}

export interface ProductMediaDraft {
	variants: string[];
	variantInput: string;
	files: File[];
	previews: string[];
	uploadedKeys: string[];
}

export interface ProductWizardState {
	step: 'basic' | 'media' | 'done';
	basic: ProductBasic;
	createdId: string;
	media: ProductMediaDraft;
	saving: boolean;
	error: string;
}

export interface ProductUpdateBody {
	id: string;
	sku: string;
	name: string;
	description: string | null;
	price: string;
	commission: number;
	variants: string[];
	photos: string[];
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
		photos: [],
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
		photos: [],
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
		photos: [],
		crt: '2026-12-05T12:00:00.000Z',
		up: null
	}
];

export function cloneInitialProducts(): Product[] {
	return INITIAL_PRODUCTS.map((p) => ({
		...p,
		variants: [...p.variants],
		photos: [...(p.photos ?? [])]
	}));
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
			previews: [],
			uploadedKeys: []
		},
		saving: false,
		error: ''
	};
}

export function toEditBody(p: Product): ProductUpdateBody {
	return {
		id: p.id,
		sku: p.sku,
		name: p.name,
		description: p.description ?? '',
		price: p.price,
		commission: p.commission,
		variants: [...p.variants],
		photos: [...(p.photos ?? [])]
	};
}

export function createProductBasic(basic: ProductBasic) {
	const payload: ProductBasic = {
		sku: basic.sku.trim() || `SKU-${crypto.randomUUID().slice(0, 8).toUpperCase()}`,
		name: basic.name.trim(),
		description: basic.description.trim(),
		price: basic.price.trim(),
		p2: basic.price.trim(),
		commission: Number(basic.commission) || 0
	};
	return post<Product, ProductBasic>('/products/new', payload, true).then((res) => ({
		res,
		payload
	}));
}

export function updateProduct(body: ProductUpdateBody) {
	return post<Product, ProductUpdateBody>('/products/update', body, true);
}

export async function uploadPhotos(productId: string, files: File[]) {
	// Presign / metadata POST using your signed admin client; swap URL/body to match backend
	const meta = files.map((f) => ({
		name: f.name,
		type: f.type,
		size: f.size,
		productId
	}));
	const res = await post<{ keys?: string[]; urls?: string[] }, { productId: string; files: typeof meta }>(
		'/products/media',
		{ productId, files: meta },
		true
	);
	const fallbackPreviews = files.map((f) => URL.createObjectURL(f));
	return {
		res,
		keys: res.data?.keys ?? fallbackPreviews,
		previews: res.data?.urls ?? fallbackPreviews
	};
}

export function fetchProducts(offset = 0, limit = 20) {
	return get<{ items: ProductDisplay[]; offset: number; count: number }>('/products', {
		offset,
		limit
	} as any);
}
