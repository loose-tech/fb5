<script lang="ts">
	import Auth from '#lib/cmp/auth.svelte';
	import Core from '#lib/cmp/core.svelte';
</script>

<div class="flex min-h-screen w-full flex-col items-center justify-center gap-4 bg-zinc-950 p-4">
	<!-- <div class="w-full max-w-xs rounded-xl border border-zinc-700/50 bg-zinc-900 p-6 shadow-xl"> -->
	<!-- 	<Core /> -->
	<!-- </div> -->
	<Auth />
	<a href="/auth" class="text-xs text-zinc-500 hover:text-zinc-300">back to tester</a>
</div>
