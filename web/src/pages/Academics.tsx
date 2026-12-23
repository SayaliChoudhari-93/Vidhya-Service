import { Link } from "react-router-dom";
import { Card, Empty, ErrorNote, Spinner } from "../components/ui";
import { usePage } from "../pageContext";
import { useSession } from "../session";
import { useCan, useLoad } from "./hooks";

type Row = Record<string, unknown>;
export function MyClassesView() {
  const s = useSession();
  const page = usePage();
  const can = useCan();
  const mine = useLoad<Row[]>("GET ~/me/classes");
  const kids = useLoad<Row[]>("GET ~/me/children");
  if (s.user?.role === "PARENT") {
    const child = (kids.data ?? []).find((c) => c.studentUserId === page.values.student_id);
    return <ChildClass classId={String(child?.classId ?? "")} />;
  }
  if (s.user?.role === "STUDENT") return <StudentClass />;
  if (!can("GET ~/me/classes")) return <Empty>No classes.</Empty>;
  return (
    <div className="grid">
      <ErrorNote error={mine.error} />
      {(mine.data ?? []).map((c) => (
        <Card key={String(c.classId)} title={`${c.name}-${c.section}`} actions={c.isClassTeacher ? <span className="chip good">class teacher</span> : undefined}>
          <p className="caption">{((c.subjects as Row[]) ?? []).map((x) => x.name).join(", ") || "No subjects assigned"}</p>
          <div className="toolbar">
            <Link className="btn" to="/attendance/attendance/register" onClick={() => page.pick("class_id", { id: String(c.classId), label: `${c.name}-${c.section}` })}>Attendance</Link>
            <Link className="btn" to="/exams/exams/marks">Marks</Link>
            <Link className="btn" to="/academics/homework/homework">Homework</Link>
          </div>
        </Card>
      ))}
    </div>
  );
}

/** A student's own division: GET ~/me/class names the class teacher and
 * each subject's teacher. */
function StudentClass() {
  const mine = useLoad<Row>("GET ~/me/class");
  if (mine.error) return <><ErrorNote error={mine.error} /><Empty>Class not known yet.</Empty></>;
  if (!mine.data) return <Spinner />;
  const c = (mine.data.class ?? {}) as Row;
  const subjects = (mine.data.subjects ?? []) as Row[];
  return (
    <div className="grid">
      <Card title="Class"><p><strong>{String(c.name)}-{String(c.section)}</strong> · {String(c.academicYear ?? "")}</p>
        {mine.data.classTeacherName ? <p className="caption">Class teacher: {String(mine.data.classTeacherName)}</p> : null}</Card>
      <Card title="Subjects">
        {subjects.length ? <ul>{subjects.map((x) => <li key={String(x.id)}>{String(x.subjectName)}{x.teacherName ? ` · ${String(x.teacherName)}` : ""}</li>)}</ul> : <Empty>No subjects assigned.</Empty>}
      </Card>
      <Card title="This week"><Link to="/academics/timetable/class">Timetable</Link> · <Link to="/academics/homework/homework">Homework</Link></Card>
    </div>
  );
}

function ChildClass({ classId }: { classId: string }) {
  const one = useLoad<Row>("GET ~/classes/{class_id}", undefined, { class_id: classId || undefined });
  const subjects = useLoad<Row[]>("GET ~/classes/{class_id}/subjects", undefined, { class_id: classId || undefined });
  if (!classId) return <Empty>Class not known yet.</Empty>;
  return (
    <div className="grid">
      <Card title="Class">{one.data ? <p><strong>{String(one.data.name)}-{String(one.data.section)}</strong> · {String(one.data.academicYear ?? "")}</p> : <Spinner />}<ErrorNote error={one.error} /></Card>
      {subjects.ready && <Card title="Subjects"><ErrorNote error={subjects.error} />
        <ul>{(subjects.data ?? []).map((x) => <li key={String(x.id)}>{String(x.subjectName ?? x.subjectId)}{x.teacherName ? ` · ${String(x.teacherName)}` : ""}</li>)}</ul></Card>}
      <Card title="This week"><Link to="/academics/timetable/class">Timetable</Link> · <Link to="/academics/homework/homework">Homework</Link></Card>
    </div>
  );
}
