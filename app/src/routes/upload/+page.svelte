<script lang="ts">
	import { onMount } from 'svelte';

	const sUrl = import.meta.env.VITE_API_URL;

	type FileRow = {
		fileId: string;
		name: string;
		ext: string;
		uploadedDate: string;
		status: string;
		state: 'public' | 'protected' | 'useronly';
		url: string;
		downloadUrl: string;
		blob: string;
		warning?: string;
	};

	let files = $state<FileRow[]>([]);
	let error = $state('');
	let uploading = $state(false);
	let dragging = $state(false);
	let isPublic = $state(false);
	let viewState = $state<'public' | 'protected' | 'useronly'>('useronly');
	let pending = $state<{ file: File; preview: string }[]>([]);

	const imageExts = new Set(['.png', '.jpg', '.jpeg', '.webp']);

	function enqueue(fileList: FileList | null) {
		if (!fileList) return;
		for (const f of fileList) {
			pending = [...pending, { file: f, preview: URL.createObjectURL(f) }];
		}
	}

	async function loadFiles() {
		error = '';
		const res = await fetch(`${sUrl}/view?state=${viewState}`, {
			credentials: 'include'
		});
		if (!res.ok) {
			const body = await res.json().catch(() => null);
			error = body?.error ?? `list failed: ${res.status}`;
			files = [];
			return;
		}
		files = await res.json();
	}

	async function uploadFile(file: File) {
		const mime = file.type || 'application/octet-stream';
		const res = await fetch(`${sUrl}/upload?name=${encodeURIComponent(file.name)}&public=${isPublic}`, {
			method: 'POST',
			credentials: 'include',
			headers: { 'Content-Type': mime },
			body: file
		});
		if (!res.ok) {
			const body = await res.json().catch(() => null);
			error = body?.error ?? `${file.name}: upload failed (${res.status})`;
		}
	}

	async function sendAll() {
		error = '';
		uploading = true;
		try {
			for (const p of pending) {
				await uploadFile(p.file);
				URL.revokeObjectURL(p.preview);
			}
			pending = [];
			await loadFiles();
		} finally {
			uploading = false;
		}
	}

	function onDrop(e: DragEvent) {
		dragging = false;
		enqueue(e.dataTransfer?.files ?? null);
	}

	onMount(loadFiles);
</script>

<div class="mx-auto flex max-w-5xl flex-col gap-4 p-5">
	<!-- 1. Upload Zone -->
	<div
		role="region"
		aria-label="File upload dropzone"
		class="rounded border-2 border-dashed p-6 text-center transition {dragging
			? 'border-blue-500 bg-blue-500/10'
			: 'border-gray-400'}"
		ondragover={(e) => {
			e.preventDefault();
			dragging = true;
		}}
		ondragleave={() => (dragging = false)}
		ondrop={(e) => {
			e.preventDefault();
			onDrop(e);
		}}
	>
		<p class="text-sm font-medium">Drag & drop files here or choose files (PNG, JPG, WEBP, PDF)</p>
		<input
			type="file"
			multiple
			class="mx-auto mt-2 block text-sm"
			onchange={(e) => {
				const input = e.currentTarget as HTMLInputElement;
				enqueue(input.files);
				input.value = '';
			}}
		/>
		<label class="mt-3 inline-flex items-center gap-2 text-xs text-gray-700">
			<input type="checkbox" bind:checked={isPublic} />
			Make public (unchecked = user-bound / protected)
		</label>
	</div>

	{#if pending.length > 0}
		<div class="flex flex-col gap-2 rounded border p-3 text-sm">
			<span class="font-medium">Ready to upload ({pending.length}):</span>
			<div class="flex flex-wrap gap-2">
				{#each pending as p, i (p.file.name + i)}
					<div class="flex items-center gap-2 rounded border px-2 py-1 text-xs">
						{#if p.file.type.startsWith('image/')}
							<img src={p.preview} alt={p.file.name} class="h-10 w-10 rounded object-cover" />
						{/if}
						<span class="max-w-40 truncate">{p.file.name}</span>
					</div>
				{/each}
			</div>
			<button
				type="button"
				disabled={uploading}
				class="w-fit rounded bg-blue-600 px-3 py-1.5 text-xs font-medium text-white disabled:opacity-50"
				onclick={sendAll}
			>
				{uploading ? 'Uploading...' : `Upload ${pending.length} file${pending.length > 1 ? 's' : ''}`}
			</button>
		</div>
	{/if}

	{#if error}
		<p class="rounded bg-red-500/10 px-3 py-2 text-sm text-red-600">{error}</p>
	{/if}

	<!-- 2. Filter -->
	<div class="flex items-center justify-between gap-2 text-sm">
		<div class="flex items-center gap-2">
			<span class="font-medium">Files:</span>
			<select bind:value={viewState} onchange={loadFiles} class="rounded border px-2 py-1">
				<option value="useronly">useronly (my files)</option>
				<option value="protected">protected</option>
				<option value="public">public</option>
			</select>
		</div>
		<button type="button" onclick={loadFiles} class="rounded border px-2.5 py-1 text-xs hover:bg-gray-50">
			Refresh
		</button>
	</div>

	<!-- 3. Photo grid — each item links straight to the image URL -->
	<div class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4">
		{#each files as f (f.fileId)}
			<div class="flex flex-col gap-1 rounded border p-2 text-sm hover:border-blue-400">
				<a href={f.url} target="_blank" rel="noreferrer" class="group flex flex-col gap-1">
					{#if f.url && imageExts.has(f.ext.toLowerCase())}
						<img src={f.url} alt={f.name} class="h-24 w-full rounded object-cover" />
					{:else}
						<div class="flex h-24 w-full items-center justify-center rounded bg-gray-100 text-2xl">
							{f.ext ? f.ext.slice(1).toUpperCase() : 'FILE'}
						</div>
					{/if}
					<span class="truncate group-hover:underline">{f.name}</span>
				</a>
				<div class="flex items-center justify-between">
					<span class="text-[10px] text-gray-500">{f.state} · {f.uploadedDate}</span>
					{#if f.downloadUrl}
						<a href={f.downloadUrl} class="text-[10px] text-blue-600 hover:underline">download</a>
					{/if}
				</div>
				{#if f.warning}
					<span class="text-[10px] text-yellow-600">{f.warning}</span>
				{/if}
			</div>
		{:else}
			<p class="col-span-full p-4 text-center text-sm text-gray-500">No files in this view yet.</p>
		{/each}
	</div>
</div>
