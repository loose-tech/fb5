<script lang="ts">
	import { onDestroy } from 'svelte';
	import { isImage, upload, type Metadata } from '#lib/upload.ts';

	type DraftFile = {
		id: string;
		file: File;
		preview: string;
	};

	let {
		of = $bindable(''),
		pr = $bindable(false),
		mine = false,
		admin = false,
		maxAttempts = 3,
		onUploaded
	}: {
		of?: string;
		pr?: boolean;
		mine?: boolean;
		admin?: boolean;
		maxAttempts?: number;
		onUploaded?: (items: Metadata[]) => void | Promise<void>;
	} = $props();

	let fileInput = $state<HTMLInputElement | null>(null);
	let drafts = $state<DraftFile[]>([]);
	let dragging = $state(false);
	let uploading = $state(false);
	let error = $state('');

	function addFiles(files: FileList | File[] | null) {
		if (!files) return;
		const next: DraftFile[] = [];
		for (const file of files) {
			next.push({
				id: crypto.randomUUID(),
				file,
				preview: URL.createObjectURL(file)
			});
		}
		drafts = [...drafts, ...next];
	}

	function removeDraft(id: string) {
		const found = drafts.find((d) => d.id === id);
		if (found) URL.revokeObjectURL(found.preview);
		drafts = drafts.filter((d) => d.id !== id);
	}

	function clearDrafts() {
		for (const d of drafts) URL.revokeObjectURL(d.preview);
		drafts = [];
	}

	async function submit() {
		if (!drafts.length || uploading) return;
		error = '';
		uploading = true;
		try {
			const created = await upload(
				drafts.map((d) => d.file),
				{
					of: of.trim() || undefined,
					pr,
					mine,
					admin,
					maxAttempts
				}
			);
			clearDrafts();
			await onUploaded?.(created);
		} catch (err) {
			error = err instanceof Error ? err.message : 'upload failed';
		} finally {
			uploading = false;
		}
	}

	onDestroy(clearDrafts);
</script>

<div
	role="region"
	aria-label="Upload files"
	class="rounded-xl border border-dashed p-4 transition {dragging
		? 'border-sky-400 bg-sky-500/10'
		: 'border-zinc-700 bg-zinc-900/80'}"
	ondragover={(e) => {
		e.preventDefault();
		dragging = true;
	}}
	ondragleave={() => (dragging = false)}
	ondrop={(e) => {
		e.preventDefault();
		dragging = false;
		addFiles(e.dataTransfer?.files ?? null);
	}}
>
	<input
		bind:this={fileInput}
		type="file"
		multiple
		class="hidden"
		onchange={(e) => {
			const el = e.currentTarget as HTMLInputElement;
			addFiles(el.files);
			el.value = '';
		}}
	/>

	{#if drafts.length === 0}
		<div class="flex flex-col items-center gap-2 py-6 text-center">
			<p class="text-sm text-zinc-200">Drop files here or browse</p>
			<button
				type="button"
				onclick={() => fileInput?.click()}
				class="rounded-lg bg-zinc-800 px-3.5 py-1.5 text-xs font-medium text-zinc-100 ring-1 ring-zinc-700 hover:bg-zinc-700"
			>
				Browse files
			</button>
		</div>
	{:else}
		<div class="flex flex-wrap items-center gap-3">
			{#each drafts as d (d.id)}
				<div
					class="relative h-24 w-24 overflow-hidden rounded-lg border border-zinc-700 bg-zinc-800"
				>
					{#if isImage(d.file.name.slice(d.file.name.lastIndexOf('.')))}
						<img src={d.preview} alt={d.file.name} class="h-full w-full object-cover" />
					{:else}
						<div
							class="flex h-full w-full items-center justify-center p-2 text-center text-[11px] text-zinc-300"
						>
							{d.file.name}
						</div>
					{/if}
					<button
						type="button"
						onclick={() => removeDraft(d.id)}
						aria-label="Remove {d.file.name}"
						class="absolute top-1 right-1 rounded bg-zinc-950/80 px-1.5 py-0.5 text-[10px] text-zinc-200 hover:bg-rose-600"
					>
						✕
					</button>
				</div>
			{/each}

			<button
				type="button"
				onclick={() => fileInput?.click()}
				aria-label="Add more files"
				class="flex h-24 w-24 items-center justify-center rounded-lg border border-dashed border-zinc-600 bg-zinc-900 text-2xl text-zinc-300 hover:border-sky-400 hover:text-sky-300"
			>
				+
			</button>
		</div>
	{/if}

	<div
		class="mt-4 flex flex-wrap items-center justify-between gap-3 border-t border-zinc-800 pt-3 text-xs"
	>
		<div class="flex flex-wrap items-center gap-2">
			<input
				type="text"
				bind:value={of}
				placeholder="owner / of (optional)"
				class="w-52 rounded-md border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 font-mono text-zinc-100 placeholder:text-zinc-500"
			/>
			<label class="inline-flex items-center gap-1.5 text-zinc-300">
				<input type="checkbox" bind:checked={pr} class="accent-sky-500" />
				<span>protected (pr)</span>
			</label>
		</div>

		<div class="flex items-center gap-2">
			{#if drafts.length > 0}
				<button
					type="button"
					disabled={uploading}
					onclick={clearDrafts}
					class="rounded-md border border-zinc-700 px-2.5 py-1.5 text-zinc-300 hover:bg-zinc-800 disabled:opacity-50"
				>
					Clear
				</button>
			{/if}
			<button
				type="button"
				disabled={uploading || drafts.length === 0}
				onclick={submit}
				class="rounded-md bg-sky-500 px-3.5 py-1.5 font-medium text-zinc-950 hover:bg-sky-400 disabled:opacity-50"
			>
				{uploading ? 'Uploading...' : `Upload (${drafts.length})`}
			</button>
		</div>
	</div>

	{#if error}
		<p class="mt-2 rounded bg-rose-950/70 px-2.5 py-1.5 text-xs text-rose-200">{error}</p>
	{/if}
</div>
