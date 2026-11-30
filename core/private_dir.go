package core

// privateDirSDDL builds an SDDL string that grants full control only to
// SYSTEM, Administrators and the current user. "D:" removes inherited ACEs;
// "OICI" propagates the grants to children.
func privateDirSDDL(userSID string) string {
	return "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + userSID + ")"
}
