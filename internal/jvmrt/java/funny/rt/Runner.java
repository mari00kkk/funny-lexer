package funny.rt;

import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.lang.reflect.Modifier;
import java.util.ArrayList;
import java.util.List;

/**
 * Запуск функций скомпилированной программы Funny из командной строки:
 *
 *     java -cp out Program <функция> [аргументы...]
 *
 * int-аргумент записывается числом, массив — как [1,2,3] (или 1,2,3; пустой — []).
 * Результаты печатаются в одну строку через пробел, массивы — как [1, 2, 3]
 * Исключение, брошенное функцией, печатается в stderr как "error: <исключение>"
 * код возврата процесса — 1. Ошибки командной строки дают код 2
 */
public final class Runner {
    private Runner() {}

    public static void run(Class<?> program, String[] args) {
        if (args.length == 0) {
            System.err.println("usage: java " + program.getName() + " <function> [args...]");
            System.err.println("functions:");
            for (Method m : functions(program)) {
                System.err.println("  " + signature(m));
            }
            System.exit(2);
        }
        Method target = null;
        for (Method m : functions(program)) {
            if (m.getName().equals(args[0])) {
                target = m;
            }
        }
        if (target == null) {
            System.err.println("error: unknown function '" + args[0] + "'");
            System.exit(2);
        }
        Class<?>[] types = target.getParameterTypes();
        if (types.length != args.length - 1) {
            System.err.println("error: " + signature(target) + " expects " + types.length
                    + " argument(s), got " + (args.length - 1));
            System.exit(2);
        }
        Object[] values = new Object[types.length];
        for (int i = 0; i < types.length; i++) {
            try {
                values[i] = parse(types[i], args[i + 1]);
            } catch (NumberFormatException e) {
                System.err.println("error: bad argument " + (i + 1) + ": '" + args[i + 1] + "'");
                System.exit(2);
            }
        }
        Object result = null;
        try {
            result = target.invoke(null, values);
        } catch (InvocationTargetException e) {
            System.err.println("error: " + e.getCause());
            System.exit(1);
        } catch (IllegalAccessException e) {
            System.err.println("error: " + e);
            System.exit(1);
        }
        System.out.println(format(result));
    }

    private static List<Method> functions(Class<?> program) {
        List<Method> out = new ArrayList<Method>();
        for (Method m : program.getDeclaredMethods()) {
            if (!Modifier.isStatic(m.getModifiers()) || !Modifier.isPublic(m.getModifiers())) {
                continue;
            }
            if (m.getName().equals("main") && m.getParameterTypes().length == 1
                    && m.getParameterTypes()[0] == String[].class) {
                continue;
            }
            out.add(m);
        }
        return out;
    }

    private static String signature(Method m) {
        StringBuilder sb = new StringBuilder(m.getName()).append('(');
        Class<?>[] ps = m.getParameterTypes();
        for (int i = 0; i < ps.length; i++) {
            if (i > 0) {
                sb.append(", ");
            }
            sb.append(ps[i] == int.class ? "int" : "int[]");
        }
        return sb.append(')').toString();
    }

    private static Object parse(Class<?> type, String s) {
        if (type == int.class) {
            return Integer.valueOf(Integer.parseInt(s.trim()));
        }
        String t = s.trim();
        if (t.startsWith("[") && t.endsWith("]")) {
            t = t.substring(1, t.length() - 1).trim();
        }
        if (t.isEmpty()) {
            return ImmutableIntArray.empty();
        }
        String[] parts = t.split(",");
        int[] a = new int[parts.length];
        for (int i = 0; i < parts.length; i++) {
            a[i] = Integer.parseInt(parts[i].trim());
        }
        return ImmutableIntArray.of(a);
    }

    private static String format(Object result) {
        if (result instanceof int[]) {
            int[] a = (int[]) result;
            StringBuilder sb = new StringBuilder();
            for (int i = 0; i < a.length; i++) {
                if (i > 0) {
                    sb.append(' ');
                }
                sb.append(a[i]);
            }
            return sb.toString();
        }
        if (result instanceof Object[]) {
            Object[] a = (Object[]) result;
            StringBuilder sb = new StringBuilder();
            for (int i = 0; i < a.length; i++) {
                if (i > 0) {
                    sb.append(' ');
                }
                sb.append(a[i]);
            }
            return sb.toString();
        }
        return String.valueOf(result);
    }
}
