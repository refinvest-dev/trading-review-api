# 시간·값·NULL 표현 규칙

상태: **확정된 Go 내부 작성 규약**. 실제 column precision·wire optional/null·canonical bytes/hash는
context와 기존 데이터 계약이 우선이다. 신규 helper·DTO·DDL·부분 수정 endpoint는 구현하지 않는다.
Snowflake 결정은 [21번](21-coding-conventions.md#aggregate-id-snowflake)을 그대로 유지한다.

## 시간의 권위와 생성 위치

| 용도 | 기준 |
|---|---|
| 새 Aggregate 생성/업무 metadata 시각 | Application이 주입된 clock/Now 함수에서 얻어 Domain에 전달 |
| lease 선점·만료·발행 유효성 | 잠금/검증 순서와 같은 조건부 저장에서 현재 DB 권위 시각 사용 |
| HTTP timeout·프로세스 수명 | Context/duration·monotonic elapsed time |
| 영속 Run deadline·보관 정책 | 절대 시각·당시 적용 policy pin 저장 |
| 원본 거래/source/review 시각 | 정본 precision/timezone 의미·provenance 보존 |

Domain의 New/전이/Restore가 time.Now를 호출하거나 Clock interface로 외부 시각을 얻지 않는다.
Application은 필요한 Now 함수/작은 clock 능력을 주입받는다. 거대한 공통 Deps/clock singleton은 만들지 않는다.
업무 시각은 command 의도와 pin 규칙에 따라 고정하고 DB-only retry에서 임의로 재선택하지 않는다.
DB lease 만료 판단은 반대로 과거 시각 pin을 재사용하지 않는다.

lease는 application host 시계만 믿지 않는다. SQL 함수의 기준 시점도 검토해야 한다. PostgreSQL now()/
transaction_timestamp()는 Tx 시작 기준이므로 잠금 대기가 길어지면 실제 검증 시점과 달라질 수 있다.
잠금 획득 후 판단 시점에 맞는 DB 시각을 사용하며 한 논리 판정에서 시각을 일관되게 결속한다. 모든 SQL에
무조건 now 또는 clock_timestamp를 넣는 규칙은 아니다. 짧은 Tx와 실제 경합 검증으로 확인한다.

## UTC·정밀도·비교

새 서비스 metadata의 시점은 UTC 기준으로 다룬다. 저장/응답 precision은 필드별 column과 정본 wire에
맞춘다. PostgreSQL timestamp는 microsecond 해상도이지만 실제 column의 precision은 더 낮을 수 있다.
새 metadata를 정규화할 때도 허용된 truncate/round·왕복 비교 규약을 필드별로 확인한다.

원본 거래 시각/source precision/hash 입력에 `UTC().Truncate(time.Microsecond)`를 일괄 적용하지 않는다.
기존 canonical bytes·hash/version은 보존하고 DB 왕복 손실이 있다면 명시된 저장 모델/정밀도 경계에서
처리한다. UTC 시점과 sourceTimezone/reviewTimezone의 IANA zone은 별도 의미다. zone을 없애거나
날짜 기준을 서버 local timezone으로 대체하지 않는다.

시점 비교에는 time.Equal/Before/After를 사용한다. time.Time의 ==는 location/monotonic 정보까지 포함해
같은 시점의 저장 전후 비교와 다를 수 있다. monotonic 정보는 직렬화된 영속 deadline의 권위가 아니다.
DB/read path를 거친 시점은 승인된 precision으로 비교하고 임의 tolerance로 경계 오류를 숨기지 않는다.
timeout duration과 UTC deadline을 같은 숫자 타입·동일 clock 의미로 섞지 않는다.

## 필수 값과 선택 값

| 계층/값 | 표현 원칙 |
|---|---|
| 필수 Domain 값 | typed ID/VO와 생성·복원·전이 검증, zero value를 유효 상태로 추정하지 않음 |
| 선택 Domain 값 | 단순 두 상태는 *T 등 명시 표현, 더 복잡한 의미에만 전용 타입 |
| nullable DB row | pgx/sql nullable 기술 타입은 해당 PostgreSQL adapter 안에서 처리 |
| Command/Result | consumer의 의미를 표현, HTTP/DB tag·driver 타입 강제 없음 |
| HTTP DTO | required/optional/nullable·omitted 규약을 승인된 schema에 맞춤 |
| non-nullable 목록 array | 결과 없음은 []로 변환, nil slice의 null 직렬화 방지 |

DB NULL·필드 없음·명시 null·0/false/빈 문자열은 같은 의미가 아니다. `nil`이나 zero 값을 SQL COALESCE/
공통 default helper로 임의 보정하지 않는다. required와 non-empty도 필드 계약에 따라 구분한다.
Present 상태의 잘못된 0 ID는 optional이라도 거절한다. 필수 시각의 zero time을 부재로 조용히 저장하지 않는다.

pointer는 선택 값을 표현할 수 있지만 mutable 내부 pointer를 getter/Snapshot으로 그대로 노출하지 않는다.
값을 복사하고 필요한 깊이까지 alias를 끊는다. generic Option[T]를 모든 필드에 일괄 적용하지 않으며
실제 동일 의미의 반복과 소비자가 있을 때만 공유한다.

## 부분 수정의 세 상태

향후 승인된 부분 수정에서 세 의미가 모두 필요하면 다음을 구분한다.

```text
미지정            -> 해당 값 변경 요청 없음
명시 null         -> 허용된 nullable 값의 해제 요청
명시 값(0/false 포함) -> 해당 값 설정 요청
```

HTTP *T만으로 omitted/null을 항상 구분할 수 있다고 가정하지 않는다. 그때만 DTO의 Present/Null/Value 등
세 상태를 가진 decode 모델을 두고 Application의 명시 명령으로 변환한다. null 해제가 불가능한 필드는
null을 거절한다. 이 규칙은 PATCH/새 endpoint나 nullable schema의 자동 도입 근거가 아니다.

## JSON·decimal·큰 ID

HTTP success/error DTO는 직접 정의하며 Domain/Snapshot/SQL row를 그대로 marshal하지 않는다.
omitempty는 유효한 0/false/빈 값을 생략할 수 있다. 필수 필드에는 결과를 확인하지 않고 붙이지 않는다.
optional details는 계약대로 생략하며 schema가 array인데 null로 보내지 않는다. decoder의 duplicate/
case-insensitive matching·extra JSON 처리도 해당 계약의 정확한 검증 요구를 따른다.

큰 ID와 decimal을 map[string]any의 기본 float64로 해석하지 않는다. typed DTO 또는 필요한 범위의
json.Number를 사용한다. ID는 현재 외부 문자열 표현과 canonical 값 검증을 유지한다. legacy UUID/외부
token/Compute 식별자를 숫자로 강제 변환하지 않는다.

금액·수량은 DecimalString/Money/sourceScale 정본을 따른다. `123.4500`을 `123.45`로 자동 보정하거나
sourceScale을 버리지 않는다. canonical hash에서의 정규화는 승인된 specification만 따른다. Go는 Compute의
분석 수치를 재계산하지 않으며 필요한 정확 비교·저장·전달에 적합한 표현만 사용한다. decimal library는
해당 실제 소비자가 생길 때 검토하며 무조건 새로운 공통 Decimal class를 만들지 않는다.

## 필드별 검증 항목

새 field/Mapper는 최소한 required/optional/null, 유효 zero/빈 값, DB 타입/precision, wire 표현,
mutable copy ownership, canonical/hash 참여 여부를 명시한다. 시간 경계·decimal scale·큰 ID·생략/null/
0/false/[]·DB 왕복을 검증한다. DB/HTTP의 부정 상태는 [오류 규칙](24-error-contracts.md)에 따라 구분한다.

근거: [Go time](https://pkg.go.dev/time), [Go JSON](https://pkg.go.dev/encoding/json),
[PostgreSQL timestamp](https://www.postgresql.org/docs/17/datatype-datetime.html),
[PostgreSQL 시각 함수](https://www.postgresql.org/docs/17/functions-datetime.html#FUNCTIONS-DATETIME-CURRENT).
