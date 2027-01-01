// OleaObscura branding for this fork. Keep brand values here so that merges from
// upstream ARTEX touch as few shared files as possible.
//
// Internal names (the ARTEX login account, ARTEX_* settings, Go package paths,
// container labels) are deliberately not renamed.

export const BRAND = {
  name: "OleaObscura",
  productName: "OleaObscura Console",
  tagline: "Authorized testing, on record.",
  description: "Scope, approvals and evidence for OleaObscura engagements.",
  mark: { png: "/brand/mark.png", webp: "/brand/mark.webp" },
  // AGPL-3.0 section 13: this must lead to the source of the version being served.
  // A deployment that carries further changes sets NEXT_PUBLIC_SOURCE_URL at build time.
  sourceUrl: process.env.NEXT_PUBLIC_SOURCE_URL || "https://github.com/bdaoud90/ARTEX/tree/oleaobscura",
  licenseUrl: "https://www.gnu.org/licenses/agpl-3.0.html",
  modifiedYear: 2027,
} as const;

/**
 * Puts the product name into a translated string that names the product.
 * Do not use it on license terms, upstream release notices or setting names:
 * there "ARTEX" has to stay.
 */
export function brandText(text: string): string {
  return text.replaceAll("ARTEX", BRAND.productName);
}
