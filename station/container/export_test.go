package container

// UseLogDriver has the executor ask the runtime to keep output with another driver, for the test that the output is whole whatever
// the runtime does.
func UseLogDriver(e *Executor, driver string) { e.logDriver = driver }
