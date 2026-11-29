// рекурсия, вложенные условия, not/or
fib(n: int)
returns r: int
uses a, b
{
    if (n < 2) {
        r = n;
    } else {
        a = fib(n - 1);
        b = fib(n - 2);
        r = a + b;
    }
}

gcd(a: int, b: int)
returns r: int
uses x, y, t
{
    x = a;
    y = b;
    while (y != 0) {
        t = x - (x / y) * y;
        x = y;
        y = t;
    }
    r = x;
}

classify(x: int)
returns r: int
{
    if (not (x > 0) and x != 0) {
        r = -1;
    } else if (x == 0 or x == 1) {
        r = 0;
    } else {
        r = 1;
    }
}
