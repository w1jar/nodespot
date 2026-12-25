// What the sign-in and password forms say for the server's error codes.
const HELPER = 'The node cannot check the password right now. Try again in a moment.';

/** The text under the sign-in form; `linux` when sign-in is with a Linux user. */
export function signInError(code: string, fallback: string, linux: boolean): string {
  if (code === 'bad_credentials') return linux ? 'Wrong user name or password. The user must be allowed to use sudo.' : 'Wrong user name or password.';
  if (code === 'rate_limited') return 'Too many tries. Wait a few minutes, then try again.';
  if (code === 'helper_unavailable') return HELPER;
  return fallback;
}

/** The text under the change-password form: the server's own message, except when the helper is away. */
export const passwordError = (code: string, fallback: string): string => (code === 'helper_unavailable' ? HELPER : fallback);
