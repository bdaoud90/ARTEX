"use client";

import * as React from "react";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { api } from "@/lib/api";
import { refreshQueries } from "@/lib/query/client";
import { queryKeys } from "@/lib/query/keys";
import type { Engagement } from "@/lib/types";
import { useActiveCompanyID } from "@/stores/company/company-store";

import {
  DAYS,
  type EngagementForm,
  emptyForm,
  formFrom,
  parseExclusions,
  toInput,
  windowText,
} from "./_state/engagement-form";

const EVENT_LABEL: Record<string, string> = {
  created: "Record created",
  superseded: "Record replaced",
  revoked: "Authorization revoked",
  exclusion_added: "Exclusion added",
  task_refused: "Refused",
  task_stopped: "Task paused",
};

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5">
      <dt className="text-muted-foreground text-xs">{label}</dt>
      <dd className="break-words text-sm">{children}</dd>
    </div>
  );
}

function Field({ id, label, hint, children }: { id: string; label: string; hint?: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
    </div>
  );
}

function RecordDetails({ record }: { record: Engagement }) {
  return (
    <dl className="grid gap-4 sm:grid-cols-2">
      <Row label="Reference">{record.reference}</Row>
      <Row label="Authorized by">{[record.signatory_name, record.signatory_title].filter(Boolean).join(", ")}</Row>
      {record.basis === "signed_document" ? (
        <>
          <Row label="Document">
            {record.document_name}, signed {record.signed_on}
          </Row>
          <Row label="Document SHA-256">
            <span className="break-all font-mono text-xs">{record.document_sha256}</span>
          </Row>
        </>
      ) : (
        <Row label="Basis">System owned by the operator, no client document</Row>
      )}
      <Row label="Valid">
        {record.valid_from} to {record.valid_until}
      </Row>
      <Row label="Testing window">{windowText(record)}</Row>
      <Row label="Recorded">
        {new Date(record.created_at).toLocaleString()} by {record.created_by}
      </Row>
    </dl>
  );
}

export default function EngagementsPage() {
  const queryClient = useQueryClient();
  const activeCompany = useActiveCompanyID();
  const [picked, setPicked] = React.useState<number | null>(null);
  const [form, setForm] = React.useState<EngagementForm | null>(null);
  const [exclusion, setExclusion] = React.useState("");
  const [revokeReason, setRevokeReason] = React.useState<string | null>(null);

  const companiesQuery = useQuery({ queryKey: queryKeys.engagementCompanies(), queryFn: api.companies });
  const companies = companiesQuery.data ?? [];
  const companyId = picked ?? activeCompany ?? companies[0]?.id ?? null;
  const query = useQuery({
    queryKey: queryKeys.engagements(companyId ?? 0),
    queryFn: () => api.companyEngagements(companyId ?? 0),
    enabled: companyId !== null,
    refetchInterval: 30_000,
  });
  const data = query.data;
  const active = data?.records.find((r) => !r.closed_at);
  const closed = data?.records.filter((r) => r.closed_at) ?? [];

  const change = useMutation({
    mutationFn: async ({ run }: { run: () => Promise<unknown>; done: string; after: () => void }) => run(),
    onSuccess: (_, { done, after }) => {
      toast.success(done);
      after();
      void refreshQueries(queryClient, { queryKey: queryKeys.engagements(companyId ?? 0) });
    },
    onError: (e) => toast.error(e.message),
  });

  function set(patch: Partial<EngagementForm>) {
    setForm((f) => f && { ...f, ...patch });
  }

  async function readDocument(file: File | undefined) {
    if (!file) return;
    if (!globalThis.crypto?.subtle) {
      set({ documentName: file.name, documentSha256: "" });
      toast.error("This browser only computes fingerprints over HTTPS or localhost. Paste the SHA-256 instead.");
      return;
    }
    const digest = await crypto.subtle.digest("SHA-256", await file.arrayBuffer());
    set({
      documentName: file.name,
      documentSha256: Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, "0")).join(""),
    });
  }

  function save(event: React.FormEvent) {
    event.preventDefault();
    if (!form || companyId === null) return;
    change.mutate({
      run: () => api.createEngagement(companyId, toInput(form)),
      done: "Engagement record saved",
      after: () => setForm(null),
    });
  }

  function addExclusion(event: React.FormEvent) {
    event.preventDefault();
    const [input] = parseExclusions(exclusion);
    if (!active || !input) return;
    change.mutate({
      run: () => api.addEngagementExclusion(active.id, input),
      done: "Exclusion added",
      after: () => setExclusion(""),
    });
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="flex flex-col gap-1">
          <h1 className="font-semibold text-xl">Engagement records</h1>
          <p className="text-muted-foreground text-sm">
            Who authorized the testing, when it may run, and what it must not touch.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {companies.length > 0 && (
            <NativeSelect
              aria-label="Client"
              value={companyId ?? ""}
              onChange={(e) => setPicked(Number(e.target.value))}
            >
              {companies.map((c) => (
                <NativeSelectOption key={c.id} value={c.id}>
                  {c.name}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          )}
          <Button
            disabled={!data}
            onClick={() =>
              setForm(active ? formFrom(active) : emptyForm(Intl.DateTimeFormat().resolvedOptions().timeZone))
            }
          >
            {active ? "Replace record" : "Add record"}
          </Button>
        </div>
      </div>

      {companiesQuery.isSuccess && companies.length === 0 && (
        <p className="text-sm">No client yet. Add a company on the Assets page, then record its authorization here.</p>
      )}
      {(companiesQuery.error || query.error) && (
        <p role="alert" className="text-destructive text-sm">
          Could not load: {(companiesQuery.error ?? query.error)?.message}
        </p>
      )}
      {data && !data.required && (
        <p role="alert" className="rounded-md border border-destructive p-3 text-sm">
          Engagement records are not enforced on this server (ARTEX_REQUIRE_ENGAGEMENT=off). Tasks run without an
          authorization on file. Exclusions still apply.
        </p>
      )}

      {data && (
        <>
          <div className="grid gap-4 lg:grid-cols-2">
            <Card>
              <CardHeader className="flex flex-row items-center justify-between gap-2">
                <CardTitle>Authorization</CardTitle>
                <Badge variant={data.authorized ? "secondary" : "destructive"}>
                  {data.authorized ? "Testing allowed now" : "Testing not allowed now"}
                </Badge>
              </CardHeader>
              <CardContent className="flex flex-col gap-4">
                {data.reason && <p className="text-sm">{data.reason}</p>}
                {active && <RecordDetails record={active} />}
                {active && (
                  <Button variant="outline" className="self-start" onClick={() => setRevokeReason("")}>
                    Revoke authorization
                  </Button>
                )}
              </CardContent>
            </Card>

            <Card>
              <CardHeader>
                <CardTitle>Exclusions</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-4">
                <p className="text-muted-foreground text-sm">
                  Tasks for this client are refused a connection to these targets. An exclusion can be added to a record
                  but not removed from it.
                </p>
                {active && active.exclusions.length > 0 && (
                  <ul className="flex flex-col gap-1 font-mono text-sm">
                    {active.exclusions.map((x) => (
                      <li key={x.id} className="break-all">
                        {x.pattern}
                        {x.kind === "domain_suffix" && (
                          <span className="font-sans text-muted-foreground"> and its subdomains</span>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
                {active ? (
                  <form className="flex gap-2" onSubmit={addExclusion}>
                    <Input
                      aria-label="Target to exclude"
                      placeholder="Domain, IP or CIDR"
                      value={exclusion}
                      onChange={(e) => setExclusion(e.target.value)}
                    />
                    <Button type="submit" variant="outline" disabled={!exclusion.trim() || change.isPending}>
                      Exclude
                    </Button>
                  </form>
                ) : (
                  <p className="text-sm">No record in force.</p>
                )}
              </CardContent>
            </Card>
          </div>

          <Card>
            <CardHeader>
              <CardTitle>Log</CardTitle>
            </CardHeader>
            <CardContent>
              {data.events.length === 0 ? (
                <p className="text-sm">Nothing recorded yet.</p>
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Time</TableHead>
                      <TableHead>Event</TableHead>
                      <TableHead>Task</TableHead>
                      <TableHead>By</TableHead>
                      <TableHead>Detail</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {data.events.map((ev) => (
                      <TableRow key={ev.id}>
                        <TableCell className="whitespace-nowrap">{new Date(ev.at).toLocaleString()}</TableCell>
                        <TableCell className="whitespace-nowrap">{EVENT_LABEL[ev.event] ?? ev.event}</TableCell>
                        <TableCell>{ev.task_id ? `#${ev.task_id}` : ""}</TableCell>
                        <TableCell>{ev.actor}</TableCell>
                        <TableCell className="min-w-64 whitespace-normal">{ev.detail}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>

          {closed.length > 0 && (
            <Card>
              <CardHeader>
                <CardTitle>Earlier records</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-6">
                {closed.map((r) => (
                  <div key={r.id} className="flex flex-col gap-3">
                    <p className="text-sm">
                      Closed {r.closed_at && new Date(r.closed_at).toLocaleString()} by {r.closed_by}: {r.closed_reason}
                    </p>
                    <RecordDetails record={r} />
                  </div>
                ))}
              </CardContent>
            </Card>
          )}
        </>
      )}

      <Sheet open={form !== null} onOpenChange={(open) => !open && setForm(null)}>
        <SheetContent className="w-full overflow-y-auto sm:max-w-xl">
          <SheetHeader>
            <SheetTitle>{active ? "Replace the record" : "Add a record"}</SheetTitle>
            <SheetDescription>
              {active
                ? "The new record takes effect at once and the current one is closed. Running tasks that it does not cover are paused."
                : "Tasks for this client can start once the record is saved and the testing window is open."}
            </SheetDescription>
          </SheetHeader>
          {form && (
            <form className="flex flex-col gap-4 px-4 pb-6" onSubmit={save}>
              <Field id="eng-reference" label="Reference" hint="Your engagement or contract number.">
                <Input
                  id="eng-reference"
                  required
                  value={form.reference}
                  onChange={(e) => set({ reference: e.target.value })}
                />
              </Field>
              <Field id="eng-basis" label="Basis">
                <NativeSelect
                  id="eng-basis"
                  className="w-full"
                  value={form.basis}
                  onChange={(e) => set({ basis: e.target.value as EngagementForm["basis"] })}
                >
                  <NativeSelectOption value="signed_document">Signed client authorization</NativeSelectOption>
                  <NativeSelectOption value="owned_system">System we own, such as a test lab</NativeSelectOption>
                </NativeSelect>
              </Field>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field id="eng-name" label="Authorized by">
                  <Input
                    id="eng-name"
                    required
                    value={form.signatoryName}
                    onChange={(e) => set({ signatoryName: e.target.value })}
                  />
                </Field>
                <Field id="eng-title" label="Title">
                  <Input
                    id="eng-title"
                    value={form.signatoryTitle}
                    onChange={(e) => set({ signatoryTitle: e.target.value })}
                  />
                </Field>
              </div>
              {form.basis === "signed_document" && (
                <>
                  <Field
                    id="eng-file"
                    label="Signed document"
                    hint="The file is not uploaded. Its name and fingerprint are recorded, so keep the original."
                  >
                    <Input id="eng-file" type="file" onChange={(e) => void readDocument(e.target.files?.[0])} />
                  </Field>
                  <div className="grid gap-4 sm:grid-cols-2">
                    <Field id="eng-doc" label="Document name">
                      <Input
                        id="eng-doc"
                        required
                        value={form.documentName}
                        onChange={(e) => set({ documentName: e.target.value })}
                      />
                    </Field>
                    <Field id="eng-signed" label="Signed on">
                      <Input
                        id="eng-signed"
                        type="date"
                        required
                        value={form.signedOn}
                        onChange={(e) => set({ signedOn: e.target.value })}
                      />
                    </Field>
                  </div>
                  <Field id="eng-sha" label="Document SHA-256">
                    <Input
                      id="eng-sha"
                      required
                      className="font-mono"
                      value={form.documentSha256}
                      onChange={(e) => set({ documentSha256: e.target.value })}
                    />
                  </Field>
                </>
              )}
              <div className="grid gap-4 sm:grid-cols-2">
                <Field id="eng-from" label="First day">
                  <Input
                    id="eng-from"
                    type="date"
                    required
                    value={form.validFrom}
                    onChange={(e) => set({ validFrom: e.target.value })}
                  />
                </Field>
                <Field id="eng-until" label="Last day">
                  <Input
                    id="eng-until"
                    type="date"
                    required
                    value={form.validUntil}
                    onChange={(e) => set({ validUntil: e.target.value })}
                  />
                </Field>
              </div>
              <Field id="eng-tz" label="Client time zone" hint="Dates and times are read in this zone.">
                <Input
                  id="eng-tz"
                  required
                  placeholder="America/Chicago"
                  value={form.timezone}
                  onChange={(e) => set({ timezone: e.target.value })}
                />
              </Field>
              <fieldset className="flex flex-col gap-2">
                <legend className="mb-2 font-medium text-sm">Testing days</legend>
                <div className="flex flex-wrap gap-4">
                  {DAYS.map((day, i) => (
                    <Label key={day} className="font-normal">
                      <Checkbox
                        checked={(form.days & (1 << i)) !== 0}
                        onCheckedChange={() => set({ days: form.days ^ (1 << i) })}
                      />
                      {day}
                    </Label>
                  ))}
                </div>
              </fieldset>
              <Label className="font-normal">
                <Checkbox checked={form.allDay} onCheckedChange={(v) => set({ allDay: v === true })} />
                Any time of day
              </Label>
              {!form.allDay && (
                <div className="grid gap-4 sm:grid-cols-2">
                  <Field id="eng-start" label="From">
                    <Input
                      id="eng-start"
                      type="time"
                      required
                      value={form.start}
                      onChange={(e) => set({ start: e.target.value })}
                    />
                  </Field>
                  <Field id="eng-end" label="To" hint="Earlier than the start means the next day.">
                    <Input
                      id="eng-end"
                      type="time"
                      required
                      value={form.end}
                      onChange={(e) => set({ end: e.target.value })}
                    />
                  </Field>
                </div>
              )}
              <Field
                id="eng-excl"
                label="Exclusions"
                hint="One domain, IP or CIDR per line. A domain also covers its subdomains."
              >
                <Textarea
                  id="eng-excl"
                  rows={4}
                  className="font-mono"
                  value={form.exclusions}
                  onChange={(e) => set({ exclusions: e.target.value })}
                />
              </Field>
              <Button type="submit" disabled={change.isPending}>
                Save record
              </Button>
            </form>
          )}
        </SheetContent>
      </Sheet>

      <Dialog open={revokeReason !== null} onOpenChange={(open) => !open && setRevokeReason(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Revoke authorization</DialogTitle>
            <DialogDescription>
              Running tasks for this client are paused and no new task can start. This cannot be undone: testing again
              needs a new record.
            </DialogDescription>
          </DialogHeader>
          <Field id="eng-reason" label="Reason">
            <Input id="eng-reason" value={revokeReason ?? ""} onChange={(e) => setRevokeReason(e.target.value)} />
          </Field>
          <DialogFooter>
            <Button
              variant="destructive"
              disabled={!revokeReason?.trim() || change.isPending}
              onClick={() =>
                active &&
                change.mutate({
                  run: () => api.revokeEngagement(active.id, revokeReason ?? ""),
                  done: "Authorization revoked",
                  after: () => setRevokeReason(null),
                })
              }
            >
              Revoke
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
