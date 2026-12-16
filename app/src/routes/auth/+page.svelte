<script lang="ts">
	import { onMount } from 'svelte';

	const sUrl = import.meta.env.VITE_API_URL;
	let me = $state<{ userid?: string; email?: string; vfy?: boolean; providers?: string[] } | null>(null);

	onMount(async () => {
		const res = await fetch(`${sUrl}/me`, { credentials: 'include' });
		me = res.ok ? await res.json() : null;
	});
</script>

<div class="flex min-h-screen w-full flex-col items-center justify-center gap-6 bg-zinc-950 p-4">
	<div class="w-full max-w-xs rounded-xl border border-zinc-700/50 bg-zinc-900 p-6 shadow-xl">
		{#if me}
			<p class="mb-2 text-center text-sm font-semibold text-zinc-100">{me.email}</p>
			<p class="mb-4 text-center text-xs text-zinc-400">
				{me.vfy ? 'verified' : 'unverified'} · {(me.providers ?? []).join(', ') || 'no providers'}
			</p>
		{:else}
			<p class="mb-4 text-center text-sm text-zinc-500">not logged in</p>
		{/if}
		<div class="flex flex-col gap-2">
			<a
				href="/auth/core"
				class="rounded-lg bg-zinc-100 py-2 text-center text-sm font-medium text-zinc-900 hover:bg-white">core</a
			>
			<a
				href="/auth/magic"
				class="rounded-lg border border-zinc-700 py-2 text-center text-sm text-zinc-200 hover:bg-zinc-800">magic</a
			>
			<a
				href="/auth/dev"
				class="rounded-lg border border-zinc-700 py-2 text-center text-sm text-zinc-200 hover:bg-zinc-800">dev</a
			>
		</div>
	</div>
	<div class="flex gap-4 text-xs text-zinc-600">
		<a href="/auth/signup" class="hover:text-zinc-400">signup</a>
		<a href="/auth/forgot" class="hover:text-zinc-400">forgot</a>
		<a href="/" class="hover:text-zinc-400">home</a>
	</div>
</div>
