import type { Engagement, EngagementExclusionInput, EngagementInput } from "@/lib/types";

export const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

export type EngagementForm = {
  reference: string;
  basis: "signed_document" | "owned_system";
  signatoryName: string;
  signatoryTitle: string;
  documentName: string;
  documentSha256: string;
  signedOn: string;
  validFrom: string;
  validUntil: string;
  timezone: string;
  days: number; // bit 0 = Sunday
  allDay: boolean;
  start: string; // HH:MM
  end: string;
  exclusions: string; // one per line
};

export function minutesToTime(minutes: number): string {
  return `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;
}

function timeToMinutes(time: string): number {
  const [h, m] = time.split(":").map(Number);
  return h * 60 + m;
}

export function windowText(e: Pick<Engagement, "window_days" | "window_start" | "window_end" | "timezone">): string {
  const days = e.window_days === 127 ? "Every day" : DAYS.filter((_, i) => e.window_days & (1 << i)).join(", ");
  const hours =
    e.window_start === undefined || e.window_end === undefined
      ? "all day"
      : `${minutesToTime(e.window_start)} to ${minutesToTime(e.window_end)}${e.window_end < e.window_start ? " the next day" : ""}`;
  return `${days}, ${hours}, ${e.timezone}`;
}

// parseExclusions reads one target per line. A domain always covers its
// subdomains: an operator who means less than that can say so in the scope.
export function parseExclusions(text: string): EngagementExclusionInput[] {
  return text
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean)
    .map((pattern) => {
      if (pattern.includes("/")) return { kind: "cidr", pattern };
      if (pattern.includes(":") || /^\d+(\.\d+){3}$/.test(pattern)) return { kind: "exact_ip", pattern };
      return { kind: "domain_suffix", pattern };
    });
}

export function emptyForm(timezone: string): EngagementForm {
  return {
    reference: "",
    basis: "signed_document",
    signatoryName: "",
    signatoryTitle: "",
    documentName: "",
    documentSha256: "",
    signedOn: "",
    validFrom: "",
    validUntil: "",
    timezone,
    days: 127,
    allDay: true,
    start: "09:00",
    end: "17:00",
    exclusions: "",
  };
}

// formFrom starts a correction from the record in force, exclusions included, so
// that none is dropped by accident.
export function formFrom(e: Engagement): EngagementForm {
  const allDay = e.window_start === undefined || e.window_end === undefined;
  return {
    reference: e.reference,
    basis: e.basis,
    signatoryName: e.signatory_name,
    signatoryTitle: e.signatory_title,
    documentName: e.document_name,
    documentSha256: e.document_sha256,
    signedOn: e.signed_on,
    validFrom: e.valid_from,
    validUntil: e.valid_until,
    timezone: e.timezone,
    days: e.window_days,
    allDay,
    start: minutesToTime(e.window_start ?? 9 * 60),
    end: minutesToTime(e.window_end ?? 17 * 60),
    exclusions: e.exclusions.map((x) => x.pattern).join("\n"),
  };
}

export function toInput(f: EngagementForm): EngagementInput {
  return {
    reference: f.reference,
    basis: f.basis,
    signatory_name: f.signatoryName,
    signatory_title: f.signatoryTitle,
    document_name: f.basis === "signed_document" ? f.documentName : "",
    document_sha256: f.basis === "signed_document" ? f.documentSha256 : "",
    signed_on: f.basis === "signed_document" ? f.signedOn : "",
    valid_from: f.validFrom,
    valid_until: f.validUntil,
    timezone: f.timezone,
    window_days: f.days,
    ...(f.allDay ? {} : { window_start: timeToMinutes(f.start), window_end: timeToMinutes(f.end) }),
    exclusions: parseExclusions(f.exclusions),
  };
}
