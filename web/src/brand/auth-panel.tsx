import { BRAND } from "./brand";

/** Left panel of the sign-in and first-time setup pages. */
export function AuthPanel() {
  return (
    <div className="hidden flex-col justify-between border-e bg-sidebar p-12 lg:flex lg:w-2/5">
      <span className="font-semibold text-sm uppercase tracking-[0.12em]">{BRAND.name}</span>
      <picture className="contents">
        <source srcSet={BRAND.mark.webp} type="image/webp" />
        <img src={BRAND.mark.png} alt={`${BRAND.name} mark`} width={224} height={224} />
      </picture>
      <div className="space-y-3">
        <p className="font-semibold text-3xl tracking-tight">{BRAND.tagline}</p>
        <p className="max-w-md text-muted-foreground">{BRAND.description}</p>
      </div>
    </div>
  );
}
