// арифметика 32-битная, как в JVM: переполнение заворачивается
big()
returns r: int
{
    r = 2147483647 + 1;
}

min_value()
returns r: int
{
    r = -2147483648;
}

mul(a: int, b: int)
returns r: int
{
    r = a * b;
}

neg_div()
returns r: int
{
    r = -2147483648 / -1;
}
