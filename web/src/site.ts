// Decides what a visitor who is not signed in sees. Kept free of React so it
// can be tested on its own.

export type Entry = 'landing' | 'login'

/** The public landing page only takes the site root, and only when enabled. */
export function entry(path: string, landing: boolean): Entry {
  return landing && (path.replace(/\/+$/, '') || '/') === '/' ? 'landing' : 'login'
}

/**
 * Where to go after signing in: back to the workspace page the visitor asked
 * for, or the studio. Only a single-segment local path is accepted, so a URL
 * such as //example.com can never send the user to another site.
 */
export function afterLogin(path: string): string {
  const page = path.replace(/\/+$/, '')
  return /^\/[a-z]+$/.test(page) && page !== '/login' ? page : '/chat'
}

/** A copyable request that works against this deployment. */
export function imageExample(origin: string): string {
  return [
    `curl ${origin}/v1/images/generations \\`,
    `  -H "Authorization: Bearer $API_KEY" \\`,
    `  -H "Content-Type: application/json" \\`,
    `  -d '{"prompt":"雨夜霓虹街头的橘猫","output_format":"webp"}'`,
  ].join('\n')
}
