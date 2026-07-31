package store

import "testing"

// Права — самое опасное место в панели: ошибка здесь не роняет сервер,
// она молча пускает не туда. Поэтому проверяем и что доступ есть,
// и что его нет.
func TestCan(t *testing.T) {
	cases := []struct {
		role    string
		section string
		want    bool
	}{
		{RoleSupport, SectionTickets, true},
		{RoleSupport, SectionStock, false},
		{RoleSupport, SectionStaff, false},
		// Заказы поддержка видит, но только смотрит: статус —
		// дело склада. Разъедется это правило — клиенту отгрузят
		// то, что не собрано.
		{RoleSupport, SectionOrders, true},
		{RoleSupport, PermOrderStatus, false},

		{RoleWarehouse, SectionOrders, true},
		{RoleWarehouse, PermOrderStatus, true},
		{RoleWarehouse, SectionStock, true},
		{RoleWarehouse, SectionTickets, false},
		{RoleWarehouse, SectionStaff, false},

		{RoleAdmin, SectionOrders, true},
		{RoleAdmin, PermOrderStatus, true},
		{RoleAdmin, SectionStock, true},
		{RoleAdmin, SectionTickets, true},
		{RoleAdmin, SectionStaff, true},

		// Покупателю в панели не доступно ничего — ни одного раздела.
		{RoleCustomer, SectionTickets, false},
		{RoleCustomer, SectionOrders, false},
		{RoleCustomer, PermOrderStatus, false},
		{RoleCustomer, SectionStock, false},
		{RoleCustomer, SectionStaff, false},

		// Мусор в роли не должен открывать доступ.
		{"", SectionTickets, false},
		{"admin ", SectionStaff, false},
		{"ADMIN", SectionStaff, false},
	}

	for _, c := range cases {
		if got := Can(c.role, c.section); got != c.want {
			t.Errorf("Can(%q, %q) = %v, ожидалось %v", c.role, c.section, got, c.want)
		}
	}
}

func TestIsStaff(t *testing.T) {
	for _, r := range StaffRoles {
		if !IsStaff(r) {
			t.Errorf("IsStaff(%q) = false, а это сотрудник", r)
		}
	}
	for _, r := range []string{RoleCustomer, "", "гость"} {
		if IsStaff(r) {
			t.Errorf("IsStaff(%q) = true, а это не сотрудник", r)
		}
	}
}

// Grants отдаёт копию: если вызывающий её испортит, таблица прав
// должна остаться прежней.
func TestGrantsIsCopy(t *testing.T) {
	got := Grants(RoleSupport)
	if len(got) == 0 {
		t.Fatal("у поддержки нет прав")
	}
	got[0] = SectionStaff
	if Can(RoleSupport, SectionStaff) {
		t.Error("правку копии видно в таблице прав — Grants отдаёт оригинал")
	}
}

// В меню попадают только разделы. Утечёт туда точечное право —
// панель нарисует вкладку «orders:status», которую нечем открыть.
func TestSectionsAreMenuOnly(t *testing.T) {
	for _, role := range StaffRoles {
		for _, s := range Sections(role) {
			if !Can(role, s) {
				t.Errorf("роль %q: раздел %q в меню, но прав на него нет", role, s)
			}
			found := false
			for _, m := range menuSections {
				if m == s {
					found = true
				}
			}
			if !found {
				t.Errorf("роль %q: %q попал в меню, а это не раздел", role, s)
			}
		}
	}
}
