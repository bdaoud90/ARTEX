import { cn } from "@/lib/utils";

import { BRAND } from "./brand";

/** The notices AGPL-3.0 sections 5 and 13 ask an interactive, modified version to show. */
export function LegalNotice({ className }: { className?: string }) {
  return (
    <p className={cn("text-xs text-muted-foreground leading-relaxed", className)}>
      Modified version of ARTEX ({BRAND.modifiedYear}). Copyright the ARTEX authors and contributors. No warranty. You
      may share it under{" "}
      <a href={BRAND.licenseUrl} target="_blank" rel="noreferrer" className="underline underline-offset-2">
        AGPL-3.0
      </a>
      .{" "}
      <a href={BRAND.sourceUrl} target="_blank" rel="noreferrer" className="underline underline-offset-2">
        Source code
      </a>
    </p>
  );
}
