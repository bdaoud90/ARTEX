import { emptyForm, formFrom, parseExclusions, toInput, windowText } from "./engagement-form.ts";
import assert from "node:assert/strict";
import test from "node:test";

const record = {
  reference: "OO-1",
  basis: "signed_document",
  signatory_name: "A. Signatory",
  signatory_title: "CTO",
  document_name: "authorization.pdf",
  document_sha256: "ab".repeat(32),
  signed_on: "2027-01-01",
  valid_from: "2027-01-04",
  valid_until: "2027-01-15",
  timezone: "America/Chicago",
  window_days: 0b0111110,
  window_start: 1080,
  window_end: 120,
  exclusions: [
    { kind: "domain_suffix", pattern: "pay.acme.test" },
    { kind: "exact_ip", pattern: "2001:db8::1" },
    { kind: "cidr", pattern: "192.0.2.0/28" },
  ],
};

test("a correction keeps every field and exclusion of the record", () => {
  assert.deepEqual(toInput(formFrom(record)), record);
});

test("exclusion kinds", () => {
  assert.deepEqual(
    parseExclusions(" pay.acme.test \n\n192.0.2.7\n10.0.0.0/8\n2001:db8::1").map((x) => x.kind),
    ["domain_suffix", "exact_ip", "cidr", "exact_ip"],
  );
});

test("all day sends no window times and an owned system no document", () => {
  const input = toInput({ ...emptyForm("UTC"), basis: "owned_system", documentName: "left over.pdf" });
  assert.equal("window_start" in input, false);
  assert.equal(input.document_name, "");
});

test("window text", () => {
  assert.equal(windowText(record), "Mon, Tue, Wed, Thu, Fri, 18:00 to 02:00 the next day, America/Chicago");
  assert.equal(windowText({ window_days: 127, timezone: "UTC" }), "Every day, all day, UTC");
});
