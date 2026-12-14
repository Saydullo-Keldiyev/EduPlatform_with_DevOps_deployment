"use client";

import { Plus, Trash2 } from "lucide-react";
import { BranchSelect } from "./BranchSelect";
import { useState } from "react";
import { patch, post, put, type List } from "@/lib/api";
import { today } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Conflict, Course, Group, GroupDetail, Room, Slot, User } from "@/lib/types";
import { Button, ErrorBox, Field, Input, Modal, Select } from "./ui";

const WEEKDAYS = [1, 2, 3, 4, 5, 6, 7];

export function ConflictList({ conflicts }: { conflicts: Conflict[] }) {
  const { t } = useI18n();
  return (
    <div className="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-900">
      <div className="mb-1 font-medium">{t("group.conflict")}:</div>
      <ul className="space-y-0.5">
        {conflicts.map((c, i) => (
          <li key={i}>
            {t(`wd.${c.weekday}` as never)} {c.start_time}–{c.end_time} · <b>{c.group_name}</b>
            {" "}({[c.room && t("group.conflictRoom"), c.teacher && t("group.conflictTeacher")].filter(Boolean).join(", ")})
          </li>
        ))}
      </ul>
    </div>
  );
}

export function ScheduleRows({ value, onChange, rooms }: { value: Slot[]; onChange: (s: Slot[]) => void; rooms: Room[] }) {
  const { t } = useI18n();
  const upd = (i: number, p: Partial<Slot>) => onChange(value.map((s, j) => (j === i ? { ...s, ...p } : s)));
  return (
    <div className="space-y-2">
      {value.map((s, i) => (
        <div key={i} className="flex flex-wrap items-center gap-2">
          <Select className="w-20" value={s.weekday} onChange={(e) => upd(i, { weekday: Number(e.target.value) })}>
            {WEEKDAYS.map((w) => <option key={w} value={w}>{t(`wd.${w}` as never)}</option>)}
          </Select>
          <Input type="time" className="w-28" value={s.start_time} onChange={(e) => upd(i, { start_time: e.target.value })} />
          <span className="text-slate-400">–</span>
          <Input type="time" className="w-28" value={s.end_time} onChange={(e) => upd(i, { end_time: e.target.value })} />
          <Select className="w-36" value={s.room_id ?? ""} onChange={(e) => upd(i, { room_id: e.target.value || null })}>
            <option value="">{t("group.room")}: —</option>
            {rooms.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
          </Select>
          <button onClick={() => onChange(value.filter((_, j) => j !== i))} className="rounded-md p-2 text-slate-400 hover:bg-rose-50 hover:text-rose-600" aria-label="remove">
            <Trash2 size={16} />
          </button>
        </div>
      ))}
      <Button size="sm" variant="secondary" onClick={() => {
        const last = value[value.length - 1];
        onChange([...value, last ? { ...last, weekday: Math.min(7, last.weekday + 2) } : { weekday: 1, start_time: "14:00", end_time: "15:30", room_id: null }]);
      }}>
        <Plus size={14} />{t("group.addSlot")}
      </Button>
    </div>
  );
}

/** Guruh yaratish yoki tahrirlash. Yaratishda jadval ham kiritiladi. */
export function GroupFormModal({ group, onClose, onSaved }: {
  group?: Group; onClose: () => void; onSaved: (g: GroupDetail) => void;
}) {
  const { t } = useI18n();
  const courses = useApi<List<Course>>("/academic/courses");
  const rooms = useApi<List<Room>>("/academic/rooms");
  const teachers = useApi<List<User>>("/users?role=teacher&active=1");
  const [f, setF] = useState({
    name: group?.name ?? "", course_id: group?.course_id ?? "", teacher_id: group?.teacher_id ?? "", room_id: group?.room_id ?? "",
    status: group?.status ?? "forming", start_date: group?.start_date ?? today(), end_date: group?.end_date ?? "",
    capacity: group?.capacity ? String(group.capacity) : "", monthly_price: group?.monthly_price != null ? String(group.monthly_price) : "",
    branch_id: group?.branch_id ?? "",
  });
  const [schedule, setSchedule] = useState<Slot[]>([{ weekday: 1, start_time: "14:00", end_time: "15:30", room_id: null }, { weekday: 3, start_time: "14:00", end_time: "15:30", room_id: null }, { weekday: 5, start_time: "14:00", end_time: "15:30", room_id: null }]);
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};
  const conflicts = error?.code === "schedule_conflict" ? (error.data.conflicts as Conflict[]) : null;

  const submit = async () => {
    const body: Record<string, unknown> = {
      name: f.name, status: f.status, start_date: f.start_date,
      capacity: f.capacity ? Number(f.capacity) : undefined,
      monthly_price: f.monthly_price !== "" ? Number(f.monthly_price) : undefined,
    };
    if (group) {
      if (f.teacher_id) body.teacher_id = f.teacher_id; else body.clear_teacher = true;
      if (f.room_id) body.room_id = f.room_id; else body.clear_room = true;
      if (f.end_date) body.end_date = f.end_date; else body.clear_end_date = true;
    } else {
      Object.assign(body, {
        course_id: f.course_id || undefined, teacher_id: f.teacher_id || undefined, room_id: f.room_id || undefined,
        branch_id: f.branch_id || undefined,
        end_date: f.end_date || undefined, schedule: schedule.map((s) => ({ ...s, room_id: s.room_id || undefined })),
      });
    }
    const g = await run(() => (group ? patch<GroupDetail>(`/academic/groups/${group.id}`, body) : post<GroupDetail>("/academic/groups", body)));
    if (g) onSaved(g);
  };

  return (
    <Modal open onClose={onClose} title={group ? group.name : t("group.new")} wide footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button busy={busy} onClick={submit}>{t("common.save")}</Button>
    </>}>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t("common.name")} error={fe.name}><Input value={f.name} onChange={set("name")} autoFocus /></Field>
        {!group && <BranchSelect value={f.branch_id} onChange={(id) => setF((x) => ({ ...x, branch_id: id, room_id: "" }))} error={fe.branch_id} />}
        <Field label={t("group.course")} error={fe.course_id}>
          <Select value={f.course_id} onChange={set("course_id")} disabled={!!group}>
            <option value="">—</option>
            {courses.data?.items.filter((c) => c.is_active || c.id === f.course_id).map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </Select>
        </Field>
        <Field label={t("group.teacher")} error={fe.teacher_id}>
          <Select value={f.teacher_id} onChange={set("teacher_id")}>
            <option value="">{t("group.noTeacher")}</option>
            {teachers.data?.items.map((u) => <option key={u.id} value={u.id}>{u.full_name}</option>)}
          </Select>
        </Field>
        <Field label={t("group.room")} error={fe.room_id}>
          <Select value={f.room_id} onChange={set("room_id")}>
            <option value="">—</option>
            {rooms.data?.items.filter((r) => r.is_active && (!f.branch_id || r.branch_id === f.branch_id)).map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
          </Select>
        </Field>
        <Field label={t("group.start")} error={fe.start_date}><Input type="date" value={f.start_date} onChange={set("start_date")} /></Field>
        <Field label={`${t("group.end")} (${t("common.optional")})`} error={fe.end_date}><Input type="date" value={f.end_date} onChange={set("end_date")} /></Field>
        <Field label={t("common.status")} error={fe.status}>
          <Select value={f.status} onChange={set("status")}>
            {(group ? ["forming", "active", "finished", "archived"] : ["forming", "active"]).map((s) => <option key={s} value={s}>{t(`gs.${s}` as never)}</option>)}
          </Select>
        </Field>
        <Field label={`${t("group.capacity")} (${t("common.optional")})`} error={fe.capacity}><Input inputMode="numeric" value={f.capacity} onChange={set("capacity")} /></Field>
        <Field label={t("group.price")} hint={t("group.priceHint")} error={fe.monthly_price} className="sm:col-span-2">
          <Input inputMode="numeric" value={f.monthly_price} onChange={set("monthly_price")} placeholder={courses.data?.items.find((c) => c.id === f.course_id)?.monthly_price?.toString()} />
        </Field>
        {!group && (
          <div className="sm:col-span-2">
            <div className="mb-1.5 text-sm font-medium text-slate-700">{t("group.schedule")}</div>
            <ScheduleRows value={schedule} onChange={setSchedule} rooms={rooms.data?.items.filter((r) => r.is_active) ?? []} />
          </div>
        )}
      </div>
      <div className="mt-3 space-y-2">
        {conflicts && <ConflictList conflicts={conflicts} />}
        {error && !conflicts && !Object.keys(fe).length && <ErrorBox error={error} />}
        {Object.keys(fe).some((k) => k.startsWith("schedule")) && <ErrorBox error={error} />}
      </div>
    </Modal>
  );
}

/** Mavjud guruh jadvalini tahrirlash. */
export function ScheduleModal({ group, value, onClose, onSaved }: {
  group: Group; value: Slot[]; onClose: () => void; onSaved: () => void;
}) {
  const { t } = useI18n();
  const rooms = useApi<List<Room>>("/academic/rooms");
  const [schedule, setSchedule] = useState<Slot[]>(value);
  const { busy, error, run } = useAction();
  const conflicts = error?.code === "schedule_conflict" ? (error.data.conflicts as Conflict[]) : null;
  return (
    <Modal open onClose={onClose} title={`${t("group.schedule")}: ${group.name}`} wide footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button busy={busy} onClick={async () => {
        if (await run(() => put(`/academic/groups/${group.id}/schedule`, { schedule: schedule.map((s) => ({ ...s, room_id: s.room_id || undefined })) }))) onSaved();
      }}>{t("common.save")}</Button>
    </>}>
      <ScheduleRows value={schedule} onChange={setSchedule} rooms={rooms.data?.items.filter((r) => r.is_active) ?? []} />
      <div className="mt-3">{conflicts ? <ConflictList conflicts={conflicts} /> : <ErrorBox error={error} />}</div>
    </Modal>
  );
}
