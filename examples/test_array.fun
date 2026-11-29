// массивы-параметры только для чтения: копия обновляется как локальная переменная
process(a: int[])
returns result: int
uses b
{
    result = a[0];
    b = a;
    b[1] = result + 1;
    assert result >= 0;
}
