"use client";

import { Pencil, Plus } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card, ErrorBox, Field, Input, Loader, Modal, PageHeader, Table, Td, Textarea } from "@/components/ui";
import { patch, post, type List } from "@/lib/api";
import { money } from "@/lib/format";
import { useAction, useApi } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import { BranchSelect } from "@/components/BranchSelect";
import type { Course, Room } from "@/lib/types";

export default function CoursesPage() {
  const { t } = useI18n();
  const courses = useApi<List<Course>>("/academic/courses");
  const rooms = useApi<List<Room>>("/academic/rooms");
  const [course, setCourse] = useState<Course | "new" | null>(null);
  const [room, setRoom] = useState<Room | "new" | null>(null);

  return (
    <>
      <PageHeader title={t("nav.courses")} />
      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2" title={t("nav.courses")} actions={<Button size="sm" onClick={() => setCourse("new")}><Plus size={14} />{t("course.new")}</Button>}>
          <Loader {...courses} empty={(d) => d.items.length === 0}>
            {(d) => (
              <Table head={[t("common.name"), t("group.price"), t("course.duration"), t("course.lessonMin"), ""]}>
                {d.items.map((c) => (
                  <tr key={c.id} className={c.is_active ? "" : "opacity-50"}>
                    <Td><span className="font-medium text-slate-900">{c.name}</span>{c.description && <div className="text-xs text-slate-400">{c.description}</div>}</Td>
                    <Td>{money(c.monthly_price)}</Td>
                    <Td>{c.duration_months ?? "—"}</Td>
                    <Td>{c.lesson_duration_min}</Td>
                    <Td><Button size="sm" variant="ghost" onClick={() => setCourse(c)}><Pencil size={14} /></Button></Td>
                  </tr>
                ))}
              </Table>
            )}
          </Loader>
        </Card>
        <Card title={t("room.title")} actions={<Button size="sm" onClick={() => setRoom("new")}><Plus size={14} />{t("common.add")}</Button>}>
          <Loader {...rooms} empty={(d) => d.items.length === 0}>
            {(d) => (
              <ul className="divide-y divide-slate-100">
                {d.items.map((r) => (
                  <li key={r.id} className="flex items-center justify-between px-4 py-2.5 text-sm">
                    <span className={r.is_active ? "font-medium" : "text-slate-400 line-through"}>{r.name}</span>
                    <span className="flex items-center gap-2">
                      {r.capacity && <Badge>{r.capacity}</Badge>}
                      <Button size="sm" variant="ghost" onClick={() => setRoom(r)}><Pencil size={14} /></Button>
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </Loader>
        </Card>
      </div>
      {course && <CourseModal course={course === "new" ? undefined : course} onClose={() => setCourse(null)} onDone={() => { setCourse(null); courses.reload(); }} />}
      {room && <RoomModal room={room === "new" ? undefined : room} onClose={() => setRoom(null)} onDone={() => { setRoom(null); rooms.reload(); }} />}
    </>
  );
}

function CourseModal({ course, onClose, onDone }: { course?: Course; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const [f, setF] = useState({
    name: course?.name ?? "", description: course?.description ?? "", monthly_price: String(course?.monthly_price ?? ""),
    duration_months: course?.duration_months ? String(course.duration_months) : "", lesson_duration_min: String(course?.lesson_duration_min ?? 90),
    is_active: course?.is_active ?? true,
  });
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};
  const submit = async () => {
    const body = {
      name: f.name, description: f.description, monthly_price: Number(f.monthly_price || 0),
      duration_months: f.duration_months ? Number(f.duration_months) : undefined,
      lesson_duration_min: Number(f.lesson_duration_min || 90), is_active: f.is_active,
    };
    if (await run(() => (course ? patch(`/academic/courses/${course.id}`, body) : post("/academic/courses", body)))) onDone();
  };
  return (
    <Modal open onClose={onClose} title={course ? course.name : t("course.new")} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button busy={busy} onClick={submit}>{t("common.save")}</Button>
    </>}>
      <div className="space-y-3">
        <Field label={t("common.name")} error={fe.name}><Input value={f.name} onChange={set("name")} autoFocus /></Field>
        <Field label={`${t("group.price")}, ${t("common.sum")}`} error={fe.monthly_price}><Input inputMode="numeric" value={f.monthly_price} onChange={(e) => setF({ ...f, monthly_price: e.target.value.replace(/\D/g, "") })} /></Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label={t("course.duration")} error={fe.duration_months}><Input inputMode="numeric" value={f.duration_months} onChange={set("duration_months")} /></Field>
          <Field label={t("course.lessonMin")} error={fe.lesson_duration_min}><Input inputMode="numeric" value={f.lesson_duration_min} onChange={set("lesson_duration_min")} /></Field>
        </div>
        <Field label={t("common.comment")}><Textarea value={f.description} onChange={set("description")} /></Field>
        {course && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.is_active} onChange={(e) => setF({ ...f, is_active: e.target.checked })} />{t("student.active")}</label>}
        {error && !Object.keys(fe).length && <ErrorBox error={error} />}
      </div>
    </Modal>
  );
}

function RoomModal({ room, onClose, onDone }: { room?: Room; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n();
  const [name, setName] = useState(room?.name ?? "");
  const [capacity, setCapacity] = useState(room?.capacity ? String(room.capacity) : "");
  const [active, setActive] = useState(room?.is_active ?? true);
  const [branch, setBranch] = useState("");
  const { busy, error, run } = useAction();
  const fe = error?.fields ?? {};
  return (
    <Modal open onClose={onClose} title={room ? room.name : t("room.new")} footer={<>
      <Button variant="secondary" onClick={onClose}>{t("common.cancel")}</Button>
      <Button busy={busy} onClick={async () => {
        const body = { name, capacity: capacity ? Number(capacity) : undefined, is_active: active, branch_id: room ? undefined : branch || undefined };
        if (await run(() => (room ? patch(`/academic/rooms/${room.id}`, body) : post("/academic/rooms", body)))) onDone();
      }}>{t("common.save")}</Button>
    </>}>
      <div className="space-y-3">
        <Field label={t("common.name")} error={fe.name}><Input value={name} onChange={(e) => setName(e.target.value)} autoFocus /></Field>
        {!room && <BranchSelect value={branch} onChange={setBranch} error={fe.branch_id} />}
        <Field label={t("room.capacity")} error={fe.capacity}><Input inputMode="numeric" value={capacity} onChange={(e) => setCapacity(e.target.value.replace(/\D/g, ""))} /></Field>
        {room && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} />{t("student.active")}</label>}
        {error && !Object.keys(fe).length && <ErrorBox error={error} />}
      </div>
    </Modal>
  );
}
