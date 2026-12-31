// The Windows half of `main`.
#include <stdlib.h>

/// An empty value takes the name out of the environment.
int unsetenv(const char *name) { return _putenv_s(name, "") == 0 ? 0 : -1; }
