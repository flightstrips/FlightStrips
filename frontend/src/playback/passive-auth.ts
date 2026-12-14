// A transitive dialog import must never acquire a live token in playback.
const unavailable = async (): Promise<never> => { throw new Error('Authentication is unavailable in historical playback.'); };
export function useAuth0() {
  return {isAuthenticated: false, isLoading: false, user: undefined,
    getAccessTokenSilently: unavailable, getAccessTokenWithPopup: unavailable,
    loginWithRedirect: unavailable, loginWithPopup: unavailable, logout: () => {}};
}
