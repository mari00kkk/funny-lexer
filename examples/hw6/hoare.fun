// HW6: логика Хоара и слабые предусловия. Доказательства — в docs/hw6.md
// requires = P, ensures = Q, invariant = I
// Функции завершения (variant) в Funny не записываются, поэтому даны комментариями

// ветвления без циклов
max3(a: int, b: int, c: int)
requires true
returns m: int
ensures m >= a and m >= b and m >= c and (m == a or m == b or m == c)
{
    if (a >= b) {
        m = a;
    } else {
        m = b;
    }
    if (c > m) {
        m = c;
    }
}

// сумма 1..n; граница 65535 исключает переполнение 32-битного int
sum_to(n: int)
requires 0 <= n and n <= 65535
returns s: int
ensures 2 * s == n * (n + 1)
uses i
{
    i = 0;
    s = 0;
    // variant: n - i
    while (i < n)
    invariant 0 <= i and i <= n and 2 * s == i * (i + 1)
    {
        i = i + 1;
        s = s + i;
    }
}

// деление с остатком повторным вычитанием
divide(a: int, b: int)
requires a >= 0 and b > 0
returns q: int, r: int
ensures a == b * q + r and 0 <= r and r < b
{
    q = 0;
    r = a;
    // variant: r
    while (r >= b)
    invariant a == b * q + r and r >= 0 and b > 0 and q >= 0
    {
        r = r - b;
        q = q + 1;
    }
}

// умножение удвоением и делением пополам: цикл с ветвлением
mul(a: int, b: int)
requires -32767 <= a and a <= 32767 and 0 <= b and b <= 32767
returns r: int
ensures r == a * b
uses m, k, h
{
    r = 0;
    m = a;
    k = b;
    // variant: k
    while (k > 0)
    invariant k >= 0 and r + m * k == a * b and -1073676289 <= m * k and m * k <= 1073676289
    {
        h = k / 2;
        if (k - 2 * h == 1) {
            r = r + m;
        }
        m = m + m;
        k = h;
    }
}
