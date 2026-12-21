<script>
	import AuthProtected from '#lib/cmp/auth-protected.svelte';
	import Header from '#lib/cmp/header.svelte';
</script>

<Header />
<AuthProtected>
	<p class="text-6xl">Hello world</p>
</AuthProtected>
