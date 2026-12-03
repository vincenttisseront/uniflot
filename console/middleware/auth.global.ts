export default defineNuxtRouteMiddleware((to) => {
  const token = useCookie<string | null>('uniflot_token')
  if (to.path === '/login') {
    if (token.value) return navigateTo('/flotte')
    return
  }
  if (!token.value) {
    return navigateTo('/login')
  }
})
