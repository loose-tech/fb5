<script lang="ts">
	import Button from '#lib/cmp/button.svelte';
	import DevProtected from '#lib/cmp/dev-protected.svelte';
	import Fields from './field.svelte';
	import {
		type Product,
		type ProductUpdateBody,
		type ProductWizardState,
		cloneInitialProducts,
		createProductBasic,
		createWizardState,
		toEditBody,
		updateProduct
	} from '#lib/products.ts';

	const steps = [
		{ id: 'basic', label: '1. Basic info' },
		{ id: 'media', label: '2. Variants & media' },
		{ id: 'done', label: '3. Done' }
	] as const;

	let page = $state({
		products: cloneInitialProducts() as Product[],
		wizardOpen: false,
		wizard: createWizardState() as ProductWizardState,
		edit: null as null | {
			id: string;
			form: ProductUpdateBody;
			saving: boolean;
			error: string;
		}
	});

	function toggleWizard() {
		if (page.wizardOpen) {
			page.wizardOpen = false;
			return;
		}
		page.wizard = createWizardState();
		page.wizardOpen = true;
	}

	function patchProduct(id: string, patch: Partial<Product>) {
		const item = page.products.find((p) => p.id === id);
		if (item) Object.assign(item, patch, { up: new Date().toISOString() });
	}

	async function handleCreateBasic(e: SubmitEvent) {
		e.preventDefault();
		const w = page.wizard;
		w.error = '';

		const name = w.basic.name.trim();
		const price = w.basic.price.trim();
		if (!name || !price) {
			w.error = 'Name and price are required.';
			return;
		}

		w.saving = true;
		const { res, payload } = await createProductBasic({ ...w.basic, name, price });
		w.saving = false;

		if (!res.success) {
			w.error = res.error ?? `Failed to create product (${res.status})`;
			return;
		}

		const created: Product = res.data ?? {
			id: crypto.randomUUID(),
			sku: payload.sku,
			name: payload.name,
			description: payload.description || null,
			price: payload.price,
			commission: payload.commission,
			variants: [],
			photos: [],
			crt: new Date().toISOString(),
			up: null
		};

		w.createdId = created.id;
		page.products.unshift(created);
		w.step = 'media';
	}

	async function saveWizardMedia() {
		const w = page.wizard;
		const current = page.products.find((p) => p.id === w.createdId);
		if (!current) return;

		w.error = '';
		w.saving = true;

		const body: ProductUpdateBody = {
			id: current.id,
			sku: current.sku,
			name: current.name,
			description: current.description,
			price: current.price,
			commission: current.commission,
			variants: [...w.media.variants],
			photos: [...w.media.previews]
		};

		const res = await updateProduct(body);
		w.saving = false;

		if (!res.success) {
			w.error = res.error ?? `Failed to update media/variants (${res.status})`;
			return;
		}

		patchProduct(current.id, {
			...(res.data ?? {}),
			variants: body.variants,
			photos: body.photos
		});
		w.step = 'done';
	}

	async function saveEdit(e: SubmitEvent) {
		e.preventDefault();
		const edit = page.edit;
		if (!edit || edit.saving) return;

		edit.error = '';
		edit.saving = true;

		const body: ProductUpdateBody = {
			id: edit.form.id,
			sku: edit.form.sku.trim(),
			name: edit.form.name.trim(),
			description: (edit.form.description ?? '').trim() || null,
			price: edit.form.price.trim(),
			commission: Number(edit.form.commission) || 0,
			variants: [...edit.form.variants],
			photos: [...edit.form.photos]
		};

		const res = await updateProduct(body);
		edit.saving = false;

		if (!res.success) {
			edit.error = res.error ?? `Update failed (${res.status})`;
			return;
		}

		patchProduct(body.id, {
			...(res.data ?? {}),
			...body
		});
		page.edit = null;
	}
</script>

<DevProtected>
	<div class="mx-auto flex max-w-4xl flex-col gap-6 p-6 text-zinc-100">
		<div class="flex items-center justify-between">
			<div>
				<h1 class="text-xl font-semibold">Products</h1>
				<p class="text-xs text-zinc-400">
					Admin POST creation, property updates, variants, and photos
				</p>
			</div>
			<Button onclick={toggleWizard}>
				{page.wizardOpen ? 'Close form' : 'Add products'}
			</Button>
		</div>

		{#if page.wizardOpen}
			<div class="rounded-xl border border-zinc-800 bg-zinc-900 p-5">
				<div class="mb-4 flex items-center gap-2 text-xs text-zinc-400">
					{#each steps as step, i (step.id)}
						<span class={page.wizard.step === step.id ? 'font-semibold text-zinc-100' : ''}>
							{step.label}
						</span>
						{#if i < steps.length - 1}<span>→</span>{/if}
					{/each}
				</div>

				{#if page.wizard.error}
					<p class="mb-3 text-xs text-red-400">{page.wizard.error}</p>
				{/if}

				{#if page.wizard.step === 'basic'}
					<form onsubmit={handleCreateBasic} class="flex flex-col gap-3">
						<Fields bind:form={page.wizard.basic} prefix="add" showMedia={false} />
						<div class="flex justify-end gap-2 pt-2">
							<Button type="submit" disabled={page.wizard.saving}>
								{page.wizard.saving ? 'Creating...' : 'Create & continue'}
							</Button>
						</div>
					</form>
				{:else if page.wizard.step === 'media'}
					<div class="flex flex-col gap-4">
						<Fields
							bind:form={page.wizard.media}
							prefix="wizard-media"
							productId={page.wizard.createdId}
						/>
						<div class="flex justify-end gap-2 pt-2">
							<Button type="button" onclick={saveWizardMedia} disabled={page.wizard.saving}>
								{page.wizard.saving ? 'Saving...' : 'Save variants & media'}
							</Button>
						</div>
					</div>
				{:else}
					<div class="flex items-center justify-between">
						<p class="text-sm text-zinc-200">Product created and media/variants saved.</p>
						<Button type="button" onclick={() => (page.wizard = createWizardState())}>
							Add another
						</Button>
					</div>
				{/if}
			</div>
		{/if}

		<div class="flex flex-col gap-3">
			{#each page.products as product (product.id)}
				<div class="rounded-xl border border-zinc-800 bg-zinc-900 p-4">
					{#if page.edit?.id === product.id}
						<form onsubmit={saveEdit} class="flex flex-col gap-3">
							{#if page.edit.error}
								<p class="text-xs text-red-400">{page.edit.error}</p>
							{/if}
							<Fields
								bind:form={page.edit.form}
								prefix={`edit-${product.id}`}
								productId={product.id}
							/>
							<div class="flex justify-end gap-2 pt-2">
								<Button
									type="button"
									onclick={() => (page.edit = null)}
									disabled={page.edit.saving}
								>
									Cancel
								</Button>
								<Button type="submit" disabled={page.edit.saving}>
									{page.edit.saving ? 'Saving...' : 'Save changes'}
								</Button>
							</div>
						</form>
					{:else}
						<div class="flex items-start justify-between gap-4">
							<div class="flex flex-col gap-1.5">
								<div class="flex items-center gap-2">
									<span class="font-medium text-zinc-100">{product.name}</span>
									<span class="rounded bg-zinc-800 px-2 py-0.5 text-xs text-zinc-400">
										{product.sku}
									</span>
								</div>
								{#if product.description}
									<p class="text-xs text-zinc-400">{product.description}</p>
								{/if}
								<p class="text-sm font-semibold text-zinc-200">
									{product.price}
									<span class="ml-2 text-xs font-normal text-zinc-400">
										commission: {product.commission}
									</span>
								</p>
								{#if product.variants.length > 0}
									<p class="text-xs text-zinc-400">
										variants: {product.variants.join(', ')}
									</p>
								{/if}
								{#if (product.photos?.length ?? 0) > 0}
									<div class="mt-1 flex gap-2">
										{#each product.photos ?? [] as src (src)}
											<img {src} alt={product.name} class="h-12 w-12 rounded object-cover" />
										{/each}
									</div>
								{/if}
							</div>
							<Button
								type="button"
								onclick={() => {
									page.edit = {
										id: product.id,
										form: toEditBody(product),
										saving: false,
										error: ''
									};
								}}
							>
								Edit
							</Button>
						</div>
					{/if}
				</div>
			{/each}
		</div>
	</div>
</DevProtected>
