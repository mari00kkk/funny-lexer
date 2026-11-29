// арифметика, if, while, short-circuit
abs(x: int)
returns r: int
{
    if (x >= 0) { r = x; } else { r = -x; }
}

sum_to(n: int)
returns s: int
uses i
{
    i = 1;
    while (i <= n) {
        s = s + i;
        i = i + 1;
    }
}

divmod(a: int, b: int)
returns q: int, r: int
{
    q = a / b;
    r = a - q * b;
}

fold()
returns r: int
{
    r = (2 + 3) * 4 - 1;
}

sum_abs(a: int[])
returns s: int
uses i
{
    i = 0;
    while (i < length(a) and a[i] != 0) {
        s = s + abs(a[i]);
        i = i + 1;
    }
}

set_first(a: int[], v: int)
returns r: int[]
{
    r = a;
    r[0] = v;
}

use_divmod(a: int, b: int)
returns r: int
uses q, m
{
    q, m = divmod(a, b);
    r = q * 100 + m;
}
