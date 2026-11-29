// неизменяемые массивы: a[i] = v создаёт копию
swap(a: int[], i: int, j: int)
returns r: int[]
uses t
{
    r = a;
    t = a[i];
    r[i] = a[j];
    r[j] = t;
}

sum(a: int[])
returns s: int
uses i
{
    i = 0;
    while (i < length(a)) {
        s = s + a[i];
        i = i + 1;
    }
}

original_untouched(a: int[])
returns before: int, after: int
uses b
{
    b = a;
    b[0] = 100;
    before = a[0];
    after = b[0];
}

get(a: int[], i: int)
returns r: int
{
    r = a[i];
}

mixed(a: int[], k: int)
returns n: int, b: int[], m: int
{
    n = length(a);
    b = a;
    b[0] = k;
    m = n * 2;
}

use_mixed(a: int[])
returns r: int
uses n, b, m
{
    n, b, m = mixed(a, 42);
    r = n * 1000 + b[0] * 10 + m;
}
