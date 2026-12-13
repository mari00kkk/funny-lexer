// подмножество для LLVM-бэкенда: int, ветвления, циклы, вызовы с одним результатом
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

gcd(a: int, b: int)
returns g: int
uses x, y
{
    x = abs(a);
    y = abs(b);
    while (x != y and x != 0 and y != 0) {
        if (x > y) { x = x - y; } else { y = y - x; }
    }
    if (x == 0) { g = y; } else { g = x; }
}

quotient(a: int, b: int)
returns q: int
{
    q = a / b;
}
