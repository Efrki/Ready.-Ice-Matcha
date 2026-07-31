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
		{RoleSupport, SectionOrders, false},
		{RoleSupport, SectionStock, false},
		{RoleSupport, SectionStaff, false},

		{RoleWarehouse, SectionOrders, true},
		{RoleWarehouse, SectionStock, true},
		{RoleWarehouse, SectionTickets, false},
		{RoleWarehouse, SectionStaff, false},

		{RoleAdmin, SectionOrders, true},
		{RoleAdmin, SectionStock, true},
		{RoleAdmin, SectionTickets, true},
		{RoleAdmin, SectionStaff, true},

		// Покупателю в панели не доступно ничего — ни одного раздела.
		{RoleCustomer, SectionTickets, false},
		{RoleCustomer, SectionOrders, false},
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

// Sections отдаёт копию: если вызывающий её испортит, таблица прав
// должна остаться прежней.
func TestSectionsIsCopy(t *testing.T) {
	got := Sections(RoleSupport)
	if len(got) == 0 {
		t.Fatal("у поддержки нет разделов")
	}
	got[0] = SectionStaff
	if Can(RoleSupport, SectionStaff) {
		t.Error("правку копии видно в таблице прав — Sections отдаёт оригинал")
	}
}
