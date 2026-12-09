<script setup lang="ts">
const role = useState<string | null>('role', () => null)
await navigateTo(role.value === 'utilisateur_chat' ? '/chat' : '/dependances')
</script>
