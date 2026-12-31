// Icon and one-line purpose for every side-menu page. The side menu, the
// page header and the command palette (Ctrl+K) all read from here, so a
// page looks the same wherever it is reached.
import {
  Activity, BadgeCheck, BookOpen, Building2, CalendarClock, CalendarDays, ClipboardCheck, DoorOpen, FileText, GraduationCap,
  HeartHandshake, History, IndianRupee, Inbox, LayoutDashboard, Library, Megaphone, MessagesSquare, NotebookPen, Plane,
  Receipt, Settings2, ShieldAlert, ShieldCheck, Siren, Trophy, UserCog, UserRound, Users, UsersRound, Wallet, Bell, Handshake,
  Contact, Baby, UserCircle, Network, Video, ScrollText, Globe, type LucideIcon,
} from "lucide-react";

export interface PageMeta { icon: LucideIcon; blurb: string }

const M: Record<string, PageMeta> = {
  "overview/home": { icon: LayoutDashboard, blurb: "Today at a glance, and what needs you" },
  "overview/school": { icon: Network, blurb: "Charts of students, attendance and staff, and the organisation chart" },
  "people/departments": { icon: Library, blurb: "Subject departments, their heads, teachers, attendance and leave" },
  "overview/platform": { icon: Building2, blurb: "Schools on the platform, onboarding and health" },
  "academics/classes": { icon: GraduationCap, blurb: "Standards, divisions, subjects and who teaches them" },
  "academics/my-classes": { icon: BookOpen, blurb: "The divisions and subjects you are part of" },
  "academics/timetable": { icon: CalendarClock, blurb: "The weekly periods, per division and school-wide" },
  "academics/homework": { icon: NotebookPen, blurb: "Set and see homework by division" },
  "academics/calendar": { icon: CalendarDays, blurb: "Academic years, terms and holidays" },
  "attendance/attendance": { icon: ClipboardCheck, blurb: "Daily register, monthly view and staff attendance" },
  "exams/exams": { icon: FileText, blurb: "Exam calendar, marks, results and report cards" },
  "learning/courses": { icon: Video, blurb: "Video lessons: for everyone, by syllabus, and premium courses" },
  "learning/syllabus": { icon: ScrollText, blurb: "What each standard studies this year" },
  "learning/all-schools": { icon: Globe, blurb: "Courses every school's students can watch" },
  "people/students": { icon: Users, blurb: "Every student: find, add, import and move" },
  "people/student": { icon: UserRound, blurb: "One student's full record" },
  "people/my-children": { icon: Baby, blurb: "Your children at school" },
  "people/teachers": { icon: UsersRound, blurb: "Teaching staff and police verification" },
  "people/parents": { icon: Contact, blurb: "Find parents and link them to their children" },
  "people/admissions": { icon: DoorOpen, blurb: "Admission register, promotions and leavers" },
  "fees/collect": { icon: IndianRupee, blurb: "Take a payment at the counter" },
  "fees/daybook": { icon: Receipt, blurb: "Today's collections, receipts and dues" },
  "fees/fee-setup": { icon: Wallet, blurb: "Fee items, plans, concessions and policy" },
  "communication/notifications": { icon: Bell, blurb: "Everything sent to you" },
  "communication/announcements": { icon: Megaphone, blurb: "Notices for the school, a standard or a division" },
  "communication/meetings": { icon: Handshake, blurb: "Parent-teacher meetings and replies" },
  "communication/family-concerns": { icon: MessagesSquare, blurb: "Private conversations about one child" },
  "communication/activities": { icon: Trophy, blurb: "Co-curricular activities, entries and winners" },
  "communication/leave": { icon: Plane, blurb: "Ask for leave and approve requests" },
  "safety/emergency": { icon: Siren, blurb: "Press for help: the principal and the people you pick are alerted at once" },
  "safety/complaints": { icon: ShieldAlert, blurb: "Raise and follow complaints, confidentially" },
  "safety/child-protection": { icon: Siren, blurb: "POCSO concerns, handled by the designated officer" },
  "safety/data-protection": { icon: ShieldCheck, blurb: "Consents, data requests, retention and incidents" },
  "safety/audit": { icon: History, blurb: "Who did what, sealed against tampering" },
  "administration/users": { icon: UserCog, blurb: "Accounts, sign-in help and profile changes" },
  "administration/custom-roles": { icon: BadgeCheck, blurb: "Roles built from permissions, and who holds them" },
  "administration/role-permissions": { icon: ShieldCheck, blurb: "What each role may do at this school, on or off" },
  "administration/settings": { icon: Settings2, blurb: "School profile, modules and alerts" },
  "account/account": { icon: UserCircle, blurb: "Your profile, sign-in and requests" },
};

const FALLBACK: PageMeta = { icon: Library, blurb: "" };
export const metaFor = (section: string, page: string): PageMeta => M[`${section}/${page}`] ?? FALLBACK;

// Icons for groups of the side menu (used when the menu is collapsed).
export const SECTION_ICON: Record<string, LucideIcon> = {
  overview: LayoutDashboard, academics: GraduationCap, attendance: ClipboardCheck, exams: FileText, people: Users,
  fees: IndianRupee, communication: Inbox, safety: HeartHandshake, administration: Settings2,
};
export const ACTIVITY_ICON = Activity;
