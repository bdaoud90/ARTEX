import { BRAND, brandText } from "@/brand/brand";
import { t } from "@/i18n";

import packageJson from "../../package.json";

const currentYear = new Date().getFullYear();

export const APP_CONFIG = {
  name: BRAND.name,
  version: packageJson.version,
  copyright: `© ${currentYear}, ARTEX authors and contributors.`,
  meta: {
    title: brandText(t("ARTEX — Autonomous Penetration Testing Console")),
    description: t("Console for the LLM-driven autonomous penetration testing system"),
  },
};
