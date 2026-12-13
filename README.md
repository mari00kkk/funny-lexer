# funny-lexer

Учебный проект по дисциплине ТВПОЯ: реализация
лексера, парсера и семантического анализатора для языка
программирования **Funny**.

## Что внутри

Проект разбит на этапы трансляции:

| Этап | Пакет | Что делает |
|------|-------|------------|
| Лексический анализ | `internal/lexer`, `internal/nfa`, `internal/dfa`, `internal/runner` | Построение NFA/DFA по спецификации токенов, минимизация (Хопкрофт), прогон входной строки |
| Синтаксический анализ | `internal/parser`, `internal/ast` | Рекурсивный спуск, построение AST |
| Семантический анализ | `internal/semantic` | Таблица символов, проверка типов, вывод типов, диагностика ошибок |

## Компилятор Funny → JVM (контрольная точка T1)

Весь конвейер собран в одно приложение `cmd/funnyc`:

```bash
go build -o funnyc ./cmd/funnyc
./funnyc build examples/t1/arith.fun -o build/classes
java -cp build/classes Arith sum_to 100        # 5050
./funnyc run examples/t1/arith.fun divmod 17 5 # 3 2
```

Подробности, формат диагностик, оптимизации, отображение типов на JVM, тесты и
ограничения — в [docs/t1.md](docs/t1.md).

## Финал: LLVM, verify, validate

`funnyc llvm | verify | validate` — LLVM-бэкенд, доказательство спецификаций через wp и Z3,
проверка оптимизаций решателем. См. [docs/tfinal.md](docs/tfinal.md).

## Логика Хоара и слабые предусловия (HW6)

Спецификации, вычисление wp и доказательства — в [docs/hw6.md](docs/hw6.md),
код — в [examples/hw6/hoare.fun](examples/hw6/hoare.fun).
