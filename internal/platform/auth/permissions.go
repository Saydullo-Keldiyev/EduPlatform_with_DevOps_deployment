package auth

import "strings"

// Huquqlar katalogi. Format: "<modul>.<amal>". "*" — hammasi, "<modul>.*" — modulning hammasi.
const (
	PermAll = "*"

	PermUsersRead    = "users.read"
	PermUsersWrite   = "users.write"
	PermRolesManage  = "roles.manage"
	PermBranches     = "branches.manage"
	PermSettings     = "settings.manage"
	PermAuditRead    = "audit.read"
	PermReportsView  = "reports.view"
	PermAutomation   = "automation.manage"
	PermMessagesSend = "messages.send"

	PermLeadsRead    = "leads.read"     // o'ziga biriktirilganlar
	PermLeadsReadAll = "leads.read_all" // barcha lidlar, qayta taqsimlash
	PermLeadsWrite   = "leads.write"
	PermLeadsReceive = "leads.receive" // avtomatik taqsimlashda lid oladi / hovuzdan oladi (operator)

	PermStudentsRead   = "students.read"
	PermStudentsWrite  = "students.write"  // tahrirlash, muzlatish, ko'chirish, chiqarish
	PermStudentsCreate = "students.create" // o'quvchi yaratish (liddan ham) va guruhga yozish
	PermGroupsRead     = "groups.read"     // o'qituvchi: faqat o'z guruhlari
	PermGroupsReadAll  = "groups.read_all" // barcha guruhlar va o'quvchilar
	PermGroupsWrite    = "groups.write"    // kurslar, xonalar, guruhlar, jadval
	PermAttendance     = "attendance.write"
	PermGrades         = "grades.write"

	PermPaymentsRead  = "payments.read"
	PermPaymentsWrite = "payments.write"
	PermInvoices      = "invoices.manage" // hisob-fakturalarni chiqarish
	PermInvoicesAdj   = "invoices.adjust" // summani tuzatish (chegirma), bekor qilish — faqat egasi
	PermExpenses      = "expenses.manage"
)

// Catalog — rollar sahifasida beriladigan huquqlar (modullar tartibida).
// Bu yerda yo'q huquqni rolga berib bo'lmaydi.
var Catalog = []string{
	PermLeadsRead, PermLeadsReadAll, PermLeadsWrite, PermLeadsReceive,
	PermStudentsRead, PermStudentsCreate, PermStudentsWrite,
	PermGroupsRead, PermGroupsReadAll, PermGroupsWrite, PermAttendance,
	PermPaymentsRead, PermPaymentsWrite, PermInvoices, PermInvoicesAdj, PermExpenses,
	PermReportsView, PermMessagesSend,
	PermUsersRead, PermUsersWrite, PermRolesManage, PermSettings,
}

func InCatalog(p string) bool {
	for _, c := range Catalog {
		if c == p {
			return true
		}
	}
	return false
}

// Can huquq to'plamida perm borligini tekshiradi ("*" va "modul.*" qo'llab-quvvatlanadi).
func Can(perms map[string]struct{}, perm string) bool {
	if _, ok := perms[PermAll]; ok {
		return true
	}
	if _, ok := perms[perm]; ok {
		return true
	}
	if mod, _, ok := strings.Cut(perm, "."); ok {
		if _, ok := perms[mod+".*"]; ok {
			return true
		}
	}
	return false
}

// SystemRole har bir yangi markazga avtomatik yaratiladigan rol.
// Markaz egasi keyinchalik o'z rollarini qo'shishi va bularni tahrirlashi mumkin
// (egasi roli bundan mustasno).
type SystemRole struct {
	Key         string
	NameUZ      string
	NameRU      string
	Permissions []string
}

const (
	RoleOwner    = "owner"
	RoleOperator = "operator"
)

var SystemRoles = []SystemRole{
	{Key: RoleOwner, NameUZ: "Markaz egasi", NameRU: "Владелец центра", Permissions: []string{PermAll}},
	{Key: "admin", NameUZ: "Administrator", NameRU: "Администратор", Permissions: []string{
		PermUsersRead, PermUsersWrite, PermStudentsRead, PermStudentsCreate, PermStudentsWrite, PermGroupsRead, PermGroupsReadAll, PermGroupsWrite,
		PermAttendance, PermGrades, PermPaymentsRead, PermPaymentsWrite, PermLeadsRead, PermLeadsReadAll,
		PermLeadsWrite, PermMessagesSend, PermReportsView,
	}},
	{Key: "sales_head", NameUZ: "Sotuv bo'limi boshlig'i", NameRU: "Руководитель отдела продаж", Permissions: []string{
		PermLeadsRead, PermLeadsReadAll, PermLeadsWrite, PermStudentsRead, PermStudentsCreate,
		PermGroupsRead, PermGroupsReadAll, PermReportsView, PermMessagesSend, PermUsersRead,
	}},
	{Key: RoleOperator, NameUZ: "Operator", NameRU: "Оператор", Permissions: []string{
		PermLeadsRead, PermLeadsWrite, PermLeadsReceive, PermStudentsRead, PermStudentsCreate,
		PermGroupsRead, PermGroupsReadAll, PermMessagesSend,
	}},
	{Key: "teacher", NameUZ: "O'qituvchi", NameRU: "Преподаватель", Permissions: []string{
		PermGroupsRead, PermStudentsRead, PermAttendance, PermGrades,
	}},
	{Key: "cashier", NameUZ: "Kassir, buxgalter", NameRU: "Кассир, бухгалтер", Permissions: []string{
		PermStudentsRead, PermGroupsRead, PermGroupsReadAll, PermPaymentsRead, PermPaymentsWrite, PermInvoices, PermExpenses, PermReportsView,
	}},
}
