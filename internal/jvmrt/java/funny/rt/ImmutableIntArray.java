package funny.rt;

import java.util.Arrays;

/**
 * Неизменяемый массив int — JVM-представление типа int[] Funny
 *
 * Присваивание элементу a[i] = v в Funny означает функциональное обновление
 * a = a.set(i, v): создаётся копия, исходный массив не меняется
 */
public final class ImmutableIntArray {
    private static final ImmutableIntArray EMPTY = new ImmutableIntArray(new int[0]);

    private final int[] data;

    private ImmutableIntArray(int[] data) {
        this.data = data;
    }

    /** Пустой массив: начальное значение локальных переменных типа int[] */
    public static ImmutableIntArray empty() {
        return EMPTY;
    }

    /** Создаёт массив из значений (копирует аргумент) */
    public static ImmutableIntArray of(int... values) {
        return new ImmutableIntArray(values.clone());
    }

    /** Элемент по индексу; ArrayIndexOutOfBoundsException при выходе за границы */
    public int get(int index) {
        return data[index];
    }

    public int length() {
        return data.length;
    }

    /** Копия массива с заменённым элементом */
    public ImmutableIntArray set(int index, int value) {
        int[] copy = data.clone();
        copy[index] = value;
        return new ImmutableIntArray(copy);
    }

    @Override
    public boolean equals(Object o) {
        return o instanceof ImmutableIntArray && Arrays.equals(data, ((ImmutableIntArray) o).data);
    }

    @Override
    public int hashCode() {
        return Arrays.hashCode(data);
    }

    @Override
    public String toString() {
        return Arrays.toString(data);
    }
}
