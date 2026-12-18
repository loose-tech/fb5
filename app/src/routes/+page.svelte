<script lang="ts">
	const sUrl = import.meta.env.VITE_API_URL;
</script>

<div class="flex min-h-screen w-full flex-col items-center justify-center gap-6 bg-zinc-950 p-4">
	<h1 class="text-center text-4xl font-bold text-zinc-100">Welcome to bentahan</h1>
	<p class="text-sm text-zinc-400">upload, sell, track — all in one place</p>
	<div class="flex gap-3">
		<a
			href="/auth"
			class="rounded-lg bg-zinc-100 px-4 py-2 text-sm font-medium text-zinc-900 hover:bg-white"
		>
			login / account
		</a>
		<a
			href="/auth/signup"
			class="rounded-lg border border-zinc-700 px-4 py-2 text-sm text-zinc-200 hover:bg-zinc-800"
		>
			sign up
		</a>
		<a
			href="/upload"
			class="rounded-lg border border-zinc-700 px-4 py-2 text-sm text-zinc-200 hover:bg-zinc-800"
		>
			upload
		</a>
	</div>
	<p class="text-xs text-zinc-600">
		auth flows: <a href="/auth/dev" class="text-blue-400 hover:underline">dev tester</a>
	</p>
</div>
