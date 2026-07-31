package store

// Роли. Повторяют CHECK из миграции 00005.
const (
	RoleCustomer  = "customer"
	RoleSupport   = "support"   // поддержка: обращения клиентов
	RoleWarehouse = "warehouse" // склад: заказы и остатки
	RoleAdmin     = "admin"     // всё сразу плюс найм
)

// Разделы панели сотрудника. Панель одна, но каждый видит своё —
// список ниже и есть источник правды о том, кто что видит.
const (
	SectionOrders  = "orders"  // заказы: статусы, отгрузка
	SectionStock   = "stock"   // склад: приёмка, списание, инвентаризация
	SectionTickets = "tickets" // обращения клиентов
	SectionStaff   = "staff"   // сотрудники: найм и увольнение
)

// sectionsByRole — что доступно каждой роли.
//
// Держим права данными, а не россыпью if'ов по хендлерам: чтобы ответить
// на вопрос «что может склад», надо прочитать четыре строки, а не весь
// пакет web. Добавить роль = добавить строку.
var sectionsByRole = map[string][]string{
	RoleSupport:   {SectionTickets},
	RoleWarehouse: {SectionOrders, SectionStock},
	RoleAdmin:     {SectionOrders, SectionStock, SectionTickets, SectionStaff},
}

// Can отвечает, доступен ли роли раздел. Единственная проверка прав
// в проекте — и на API, и на отрисовку панели.
func Can(role, section string) bool {
	for _, s := range sectionsByRole[role] {
		if s == section {
			return true
		}
	}
	return false
}

// Sections — разделы роли; фронтенд по ним рисует меню.
// Возвращаем копию: чужой код не должен уметь править таблицу прав.
func Sections(role string) []string {
	src := sectionsByRole[role]
	out := make([]string, len(src))
	copy(out, src)
	return out
}

// IsStaff — любой сотрудник, то есть не покупатель.
func IsStaff(role string) bool { return len(sectionsByRole[role]) > 0 }

// StaffRoles — роли, которые можно выдать при найме (покупателя не выдают).
var StaffRoles = []string{RoleSupport, RoleWarehouse, RoleAdmin}

// IsAssignableRole — можно ли назначить такую роль сотруднику.
func IsAssignableRole(role string) bool {
	for _, r := range StaffRoles {
		if r == role {
			return true
		}
	}
	return false
}
