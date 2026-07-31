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
	SectionOrders  = "orders"  // заказы: смотреть и искать
	SectionStock   = "stock"   // склад: приёмка, списание, инвентаризация
	SectionTickets = "tickets" // обращения клиентов
	SectionStaff   = "staff"   // сотрудники: найм и увольнение
)

// Права на отдельные действия внутри разделов. В меню их нет: раздел
// «Заказы» открыт и складу, и поддержке, но двигать статус заказа
// поддержка не должна — она отвечает на вопросы, а не отгружает.
const (
	PermOrderStatus = "orders:status" // менять статус заказа
)

// menuSections — вкладки панели в порядке отображения. Всё, чего здесь
// нет (например «orders:status»), остаётся правом, но вкладку не рисует.
var menuSections = []string{SectionOrders, SectionStock, SectionTickets, SectionStaff}

// grantsByRole — что доступно каждой роли: разделы и точечные права
// вперемешку, потому что проверяются они одинаково.
//
// Держим права данными, а не россыпью if'ов по хендлерам: чтобы ответить
// на вопрос «что может склад», надо прочитать четыре строки, а не весь
// пакет web. Добавить роль = добавить строку.
var grantsByRole = map[string][]string{
	// Поддержке заказы нужны, чтобы отвечать на «где мой заказ»,
	// но только на чтение.
	RoleSupport:   {SectionTickets, SectionOrders},
	RoleWarehouse: {SectionOrders, PermOrderStatus, SectionStock},
	RoleAdmin: {SectionOrders, PermOrderStatus, SectionStock,
		SectionTickets, SectionStaff},
}

// Can отвечает, разрешён ли роли раздел или действие. Единственная
// проверка прав в проекте — и на API, и на отрисовку панели.
func Can(role, grant string) bool {
	for _, g := range grantsByRole[role] {
		if g == grant {
			return true
		}
	}
	return false
}

// Sections — вкладки роли; фронтенд по ним рисует меню.
// Собираем заново из menuSections, а не отдаём кусок таблицы: так порядок
// вкладок одинаков у всех ролей, а точечные права в меню не протекают.
func Sections(role string) []string {
	out := []string{}
	for _, s := range menuSections {
		if Can(role, s) {
			out = append(out, s)
		}
	}
	return out
}

// Grants — все права роли; панель по ним решает, какие кнопки рисовать.
// Возвращаем копию: чужой код не должен уметь править таблицу прав.
func Grants(role string) []string {
	src := grantsByRole[role]
	out := make([]string, len(src))
	copy(out, src)
	return out
}

// IsStaff — любой сотрудник, то есть не покупатель.
func IsStaff(role string) bool { return len(grantsByRole[role]) > 0 }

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
