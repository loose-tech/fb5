<script lang="ts">
	import Button from '#lib/cmp/button.svelte';
	import DevProtected from '#lib/cmp/dev-protected.svelte';
	import Input from '#cmp/input.svelte';
	import {
		type Product,
		type ProductUpdateParams,
		type ProductWizardState,
		cloneInitialProducts,
		createProductBasic,
		createWizardState,
		toEditForm,
		updateProductQuery,
		upload
	} from '#lib/products.ts';

	let products = $state<Product[]>(cloneInitialProducts());
	let showAddForm = $state(false);
	let wizard = $state<ProductWizardState>(createWizardState());
	let isDragging = $state(false);

	let editingId = $state<string | null>(null);
	let editForm = $state<ProductUpdateParams>({
		id: '',
		sku: '',
		name: '',
		description: '',
		price: '',
		commission: 0
	});
	let rowError = $state('');

	function openAddForm() {
		wizard = createWizardState();
		showAddForm = true;
	}

	async function handleCreateBasic(e: SubmitEvent) {
		e.preventDefault();
		wizard.error = '';
		if (!wizard.basic.name.trim() || !wizard.basic.price.trim()) {
			wizard.error = 'Name and price are required.';
			return;
		}

		wizard.saving = true;
		const { res, payload } = await createProductBasic(wizard.basic);
		wizard.saving = false;

		if (!res.success) {
			wizard.error = res.error ?? `Failed to create product (${res.status})`;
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
			crt: new Date().toISOString(),
			up: null
		};

		wizard.createdId = created.id;
		products = [created, ...products];
		wizard.step = 'media';
	}

	function addVariant() {
		const v = wizard.media.variantInput.trim();
		if (!v || wizard.media.variants.includes(v)) return;
		wizard.media.variants = [...wizard.media.variants, v];
		wizard.media.variantInput = '';
	}

	function removeVariant(variant: string) {
		wizard.media.variants = wizard.media.variants.filter((item) => item !== variant);
	}

	async function handleFiles(fileList: FileList | File[]) {
		const incoming = Array.from(fileList).filter((f) => f.type.startsWith('image/'));
		if (!incoming.length) return;
		wizard.media.files = [...wizard.media.files, ...incoming];
		const urls = await upload(incoming);
		wizard.media.previews = [...wizard.media.previews, ...urls];
	}

	function onDrop(e: DragEvent) {
		e.preventDefault();
		isDragging = false;
		if (e.dataTransfer?.files) {
			void handleFiles(e.dataTransfer.files);
		}
	}

	function onFileChange(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		if (input.files) {
			void handleFiles(input.files);
		}
	}

	async function saveMediaAndVariants() {
		wizard.error = '';
		wizard.saving = true;

		const res = await updateProductQuery({
			id: wizard.createdId,
			variants: wizard.media.variants.join(',')
		});
		wizard.saving = false;

		if (!res.success) {
			wizard.error = res.error ?? `Failed to update media/variants (${res.status})`;
			return;
		}

		products = products.map((p) =>
			p.id === wizard.createdId
				? {
						...p,
						...(res.data ?? {}),
						variants: wizard.media.variants,
						up: new Date().toISOString()
					}
				: p
		);
		wizard.step = 'done';
	}

	function startEdit(p: Product) {
		rowError = '';
		editingId = p.id;
		editForm = toEditForm(p);
	}

	function cancelEdit() {
		editingId = null;
		rowError = '';
	}

	async function saveEditQueryParams(e: SubmitEvent) {
		e.preventDefault();
		rowError = '';

		const params: Record<string, string | number> = {
			id: editForm.id,
			sku: editForm.sku.trim(),
			name: editForm.name.trim(),
			description: editForm.description.trim(),
			price: editForm.price.trim(),
			commission: Number(editForm.commission) || 0
		};

		const res = await updateProductQuery(params);
		if (!res.success) {
			rowError = res.error ?? `Update failed (${res.status})`;
			return;
		}

		products = products.map((p) =>
			p.id === editForm.id
				? {
						...p,
						...(res.data ?? {}),
						sku: params.sku as string,
						name: params.name as string,
						description: (params.description as string) || null,
						price: params.price as string,
						commission: params.commission as number,
						up: new Date().toISOString()
					}
				: p
		);
		editingId = null;
	}
</script>

<DevProtected>
	<div class="mx-auto flex max-w-4xl flex-col gap-6 p-6 text-zinc-100">
		<div class="flex items-center justify-between">
			<div>
				<h1 class="text-xl font-semibold">Products</h1>
				<p class="text-xs text-zinc-400">
					Step-by-step creation, media stub, and query-param updates
				</p>
			</div>
			<Button onclick={openAddForm}>
				{showAddForm ? 'Close form' : 'Add products'}
			</Button>
		</div>

		{#if showAddForm}
			<div class="rounded-xl border border-zinc-800 bg-zinc-900 p-5">
				<div class="mb-4 flex items-center gap-2 text-xs text-zinc-400">
					<span class={wizard.step === 'basic' ? 'font-semibold text-zinc-100' : ''}>
						1. Basic info
					</span>
					<span>→</span>
					<span class={wizard.step === 'media' ? 'font-semibold text-zinc-100' : ''}>
						2. Variants & media
					</span>
					<span>→</span>
					<span class={wizard.step === 'done' ? 'font-semibold text-zinc-100' : ''}>3. Done</span>
				</div>

				{#if wizard.error}
					<p class="mb-3 text-xs text-red-400">{wizard.error}</p>
				{/if}

				{#if wizard.step === 'basic'}
					<form onsubmit={handleCreateBasic} class="flex flex-col gap-3">
						<Input id="sku" bind:value={wizard.basic.sku} placeholder="SKU (optional)" />
						<Input id="name" bind:value={wizard.basic.name} placeholder="Product name" />
						<Input id="desc" bind:value={wizard.basic.description} placeholder="Description" />
						<Input id="price" bind:value={wizard.basic.price} placeholder="Price (e.g. 499.0000)" />
						<Input
							id="commision"
							bind:value={wizard.basic.commission}
							type="number"
							placeholder="Commission"
						/>
						<div class="flex justify-end gap-2 pt-2">
							<Button type="submit" disabled={wizard.saving}>
								{wizard.saving ? 'Creating...' : 'Create & continue'}
							</Button>
						</div>
					</form>
				{:else if wizard.step === 'media'}
					<div class="flex flex-col gap-4">
						<div class="flex flex-col gap-2">
							<p class="text-sm font-medium">Variants</p>
							<div class="flex gap-2">
								<Input
									bind:value={wizard.media.variantInput}
									placeholder="Add variant (e.g. XL, Red)"
								/>
								<Button type="button" onclick={addVariant}>Add</Button>
							</div>
							{#if wizard.media.variants.length > 0}
								<div class="flex flex-wrap gap-2 pt-1">
									{#each wizard.media.variants as variant}
										<span class="flex items-center gap-2 rounded bg-zinc-800 px-2.5 py-1 text-xs">
											{variant}
											<button
												type="button"
												class="text-zinc-400 hover:text-zinc-100"
												onclick={() => removeVariant(variant)}
											>
												×
											</button>
										</span>
									{/each}
								</div>
							{/if}
						</div>

						<div class="flex flex-col gap-2">
							<p class="text-sm font-medium">Photo upload (stub)</p>
							<div
								role="region"
								aria-label="Photo dropzone"
								ondragover={(e) => {
									e.preventDefault();
									isDragging = true;
								}}
								ondragleave={() => (isDragging = false)}
								ondrop={onDrop}
								class={`flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed p-6 text-center text-xs ${
									isDragging ? 'border-zinc-300 bg-zinc-800/80' : 'border-zinc-700 bg-zinc-950/60'
								}`}
							>
								<p class="text-zinc-300">Drag & drop photos here, or pick files</p>
								<input
									type="file"
									accept="image/*"
									multiple
									onchange={onFileChange}
									class="text-xs text-zinc-400"
								/>
							</div>

							{#if wizard.media.previews.length > 0}
								<div class="grid grid-cols-4 gap-2 pt-2">
									{#each wizard.media.previews as src}
										<img {src} alt="Preview" class="h-20 w-full rounded object-cover" />
									{/each}
								</div>
							{/if}
						</div>

						<div class="flex justify-end gap-2 pt-2">
							<Button type="button" onclick={saveMediaAndVariants} disabled={wizard.saving}>
								{wizard.saving ? 'Saving...' : 'Save variants & media'}
							</Button>
						</div>
					</div>
				{:else}
					<div class="flex items-center justify-between">
						<p class="text-sm text-zinc-200">Product created and media/variants step completed.</p>
						<Button type="button" onclick={openAddForm}>Add another</Button>
					</div>
				{/if}
			</div>
		{/if}

		{#if rowError}
			<p class="text-xs text-red-400">{rowError}</p>
		{/if}

		<div class="flex flex-col gap-3">
			{#each products as product (product.id)}
				<div class="rounded-xl border border-zinc-800 bg-zinc-900 p-4">
					{#if editingId === product.id}
						<form onsubmit={saveEditQueryParams} class="flex flex-col gap-3">
							<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
								<Input id="sku" bind:value={editForm.sku} placeholder="SKU" />
								<Input id="name" bind:value={editForm.name} placeholder="Name" />
								<Input id="desc" bind:value={editForm.description} placeholder="Description" />
								<Input id="price" bind:value={editForm.price} placeholder="Price" />
								<Input
									id="commision"
									bind:value={editForm.commission}
									type="number"
									placeholder="Commission"
								/>
							</div>
							<div class="flex justify-end gap-2">
								<Button type="button" onclick={cancelEdit}>Cancel</Button>
								<Button type="submit">Save (query params)</Button>
							</div>
						</form>
					{:else}
						<div class="flex items-start justify-between gap-4">
							<div>
								<div class="flex items-center gap-2">
									<span class="font-medium text-zinc-100">{product.name}</span>
									<span class="rounded bg-zinc-800 px-2 py-0.5 text-xs text-zinc-400">
										{product.sku}
									</span>
								</div>
								{#if product.description}
									<p class="mt-1 text-xs text-zinc-400">{product.description}</p>
								{/if}
								<p class="mt-2 text-sm font-semibold text-zinc-200">
									{product.price}
									<span class="ml-2 text-xs font-normal text-zinc-400">
										commission: {product.commission}
									</span>
								</p>
								{#if product.variants.length > 0}
									<p class="mt-1 text-xs text-zinc-400">
										variants: {product.variants.join(', ')}
									</p>
								{/if}
							</div>
							<Button type="button" onclick={() => startEdit(product)}>Edit</Button>
						</div>
					{/if}
				</div>
			{/each}
		</div>
	</div>
</DevProtected>
