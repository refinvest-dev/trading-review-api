# C12 결정 자료 — `sourceRowHash`의 정의

상태: **채택됐다**(2026-12-28). Context [ADR-109](https://github.com/refinvest-dev/context/blob/8c7c05f00d4cddd7538d24d0c4764dea01ae859f/docs/DECISIONS.md)가 아래의 안 A를 정했다. 정본은 Context의 [데이터 수명 주기 5.2](https://github.com/refinvest-dev/context/blob/8c7c05f00d4cddd7538d24d0c4764dea01ae859f/docs/trading-review/TRADING_DATA_LIFECYCLE.md#52-source-row-hash)이며, 아래는 결정 전에 쓴 자료다.

`sourceRowHash`는 거래의 근거가 된 CSV 행 하나를 가리키는 SHA-256이다. Compute가 만들고, Go가 저장해 [근거 조회](review-unit-evidence.md)로 owner에게 보낸다.
[근거 조회 연결 시험](https://github.com/refinvest-dev/integration/pull/108)에서 계약의 정의와 실제 값이 다르다는 것이 드러났다.

## 결론

**계약을 실제 값에 맞춘다. CSV 줄을 줄바꿈까지 그대로 hash한 값으로 정한다.** (아래의 안 A)

- 저장된 행을 하나도 고치지 않아도 계약과 맞는다. 다른 안은 이미 저장된 행을 계약에 맞출 방법이 없다.
- 셀 기준 정의의 장점(줄바꿈이나 따옴표만 다른 파일에서도 같은 값)을 쓰는 곳이 없다. 이 값을 서로 비교하는 제품 code를 찾지 못했다.
- owner가 자기 CSV로 값을 직접 확인할 수 있다. 셀 기준은 전용 JSON을 만들어야 한다.

운영에 저장된 행이 있는지는 확인하지 않았다. **아직 없다면** 안 B의 저장 문제는 사라진다. 그래도 얻는 것이 없는 변경이라 권고는 같다.

## 지금은 정의가 셋이다

| 정의 | 어디에 있는가 | hash의 입력 |
|---|---|---|
| 셀 | [Data Lifecycle §5.2](https://github.com/refinvest-dev/context/blob/68949b5b618f9c099c7c771ccca16185e26dcd7c/docs/trading-review/TRADING_DATA_LIFECYCLE.md#52-source-row-hash) | dialect와 모든 셀의 header·값을 담은 canonical JSON. "물리 CSV line byte hash가 아니다"라고 적혀 있다 |
| 줄(줄바꿈 포함) | [Compute의 parser](https://github.com/refinvest-dev/compute-api/blob/4deca52ce4abf038a39031413fe7c63a57e4d173/src/refinvest/trading_review/parser.py#L134-L142) | 그 행의 byte 그대로 |
| 줄(줄바꿈 제외) | [integration의 fixture 검증기](https://github.com/refinvest-dev/integration/blob/0c4ff541a41bbe85f68136f9165a70c233b6df70/scripts/trading_review_raw_v3_validator.py#L245) | 그 행의 byte에서 CRLF를 뺀 것 |

- Compute는 이 기능이 처음 들어온 `40d6a60`(2026-10-08)부터 줄바꿈을 포함했다. 그 뒤로 바뀐 적이 없으므로 **저장된 행은 모두 이 정의다**.
- fixture `binance-usds-v1-raw-v3`에는 이 hash가 125개 있다. 123개가 줄바꿈을 뺀 정의와 일치했고, 나머지 2개는 header가 일부러 틀린 파일이라 parser로 읽지 못했다.
  다른 두 정의와 일치한 것은 없다. 이 값을 Compute 출력과 비교하는 검사는 찾지 못했다. 그래서 차이가 드러나지 않았다.
- 고정 hash vector의 `sourceRowHash`는 `bbbb…` 같은 자리 채움 값이라 어느 정의도 고정하지 않는다.
- Go와 Core는 64자리 16진수인지만 본다. CSV를 읽지 않으므로 어느 정의인지 알 수 없다.

## 두 정의가 갈리는 곳

Compute의 실제 parser로 같은 거래 한 행을 바꿔 가며 잰 결과다.

| 원래 파일과 다른 점 | 줄(지금 값) | 셀(계약) |
|---|---|---|
| 줄바꿈만 LF → CRLF | 달라짐 | 같음 |
| 마지막 행에 줄바꿈이 없음 | 달라짐 | 같음 |
| 셀을 따옴표로 감쌈 | 달라짐 | 같음 |
| 파일 앞의 BOM | 같음 | 같음 |
| 모르는 열이 하나 더 있음 | 달라짐 | 달라짐 |
| 열의 순서가 다름 | 달라짐 | 달라짐 |
| `100.10` → `100.1` | 달라짐 | 달라짐 |

갈리는 것은 **표기만 다르고 셀은 같은 경우**뿐이다. 그런 두 행의 hash를 비교하는 곳이 있어야 셀 정의가 쓸모 있다.

## 누가 이 값을 쓰는가

| 곳 | 쓰임 | 정의를 바꾸면 |
|---|---|---|
| record ID·record hash, `ledgerContentHash`, manifest hash | 쓰지 않음 | 그대로 |
| 원본 행 snapshot의 ID | 쓰지 않음. 파일 ID와 행 번호로 만든다 | 그대로. [이 점이 문제가 된다](#저장된-행을-새-정의로-바꿀-수-있는가) |
| 같은 체결 행 합치기 | 거래 내용으로 판단한다 | 그대로 |
| 정규화 결과의 `resultHash` | 원본 행 section에 들어간다 | **바뀐다** |
| 분석 입력 파일과 `analysisInputHash` | 파일 안에 들어간다 | **바뀐다** |
| 분석의 계산과 결과 | 계산에 쓰지 않고, 결과는 snapshot ID로 가리킨다 | 계산 값은 그대로 |
| 근거 조회의 응답 | 그대로 보낸다 | 값이 바뀐다 |

## 선택지

| | A. 계약을 지금 값에 맞춤 | B. Compute를 계약에 맞춤 | C. 줄바꿈을 뺀 줄로 통일 |
|---|---|---|---|
| 저장된 행 | 모두 계약에 맞음 | 모두 계약에 어긋남 | 모두 계약에 어긋남 |
| Context | 문서의 정의 | 정의를 확정할 고정 vector, version | 문서의 정의, version |
| Compute | 없음 | parser, 구현 digest | parser, 구현 digest |
| Import pin | 없음 | 새 구현의 승인과 설치 | 새 구현의 승인과 설치 |
| fixture 40개 | hash와 그것을 담은 record hash를 다시 계산 | A와 같이 다시 계산 | 그대로 |
| Go·Core·Web | 없음 | 정의를 구분해 보여 주려면 필요 | 정의를 구분해 보여 주려면 필요 |
| 줄바꿈만 다른 파일 | 값이 다름 | 값이 같음 | 값이 같음 |
| 따옴표만 다른 파일 | 값이 다름 | 값이 같음 | 값이 다름 |
| owner의 직접 확인 | 줄 하나를 그대로 hash | 정해진 JSON을 만들어 hash | 줄바꿈을 떼고 hash |

- **안 B**는 같은 셀이면 같은 값이라는 뜻이 가장 분명하다. 여러 번 내려받은 파일의 행을 맞춰 보는 기능이 생기면 필요하다. 지금은 그 일을 record ID가 한다.
- **안 C**는 fixture와 맞지만 B처럼 저장된 행을 어긋나게 만든다. 얻는 것은 마지막 행과 줄바꿈의 차이뿐이다.

안 A의 약점은 둘이다.

- 마지막 행에 줄바꿈이 없으면, 내용이 같은 다른 행과 값이 다르다.
- header가 hash에 들어가지 않는다. 열 순서가 다른 두 파일의 같은 줄은 뜻이 달라도 값이 같다. 어느 파일의 행인지는 파일 ID와 파일 전체의 SHA-256이 정한다.

## 저장된 행을 새 정의로 바꿀 수 있는가

안 B와 C에서 생기는 질문이다. **어느 방법으로도 전부 바꿀 수는 없다.**

| 방법 | 가능한가 |
|---|---|
| 저장된 값을 고쳐 쓰기 | 안 된다. DB trigger가 발행된 행의 `UPDATE`를 막고, 정본도 snapshot을 다시 쓰지 않는다고 정한다. 고치면 발행된 `resultHash`를 다시 계산했을 때 맞지 않는다 |
| snapshot에서 다시 계산 | 거래 행은 안 된다. UID와 거래·주문 번호의 원문을 남기지 않는다. Position 행은 원래 파일에 모르는 열이 없었고 열 순서를 알 때만 셀 정의로 계산할 수 있다 |
| 원본 파일을 다시 읽기 | 승인된 원본은 7일 뒤 지운다. 그 전에도 아래의 충돌이 있다 |
| 사용자가 다시 올리기 | 된다. 새 ImportSession이라 새 행으로 저장된다. 이전 행은 그대로 남는다 |
| 그대로 두고 표시로 구분 | 된다. 정의를 바꿀 때 `evidenceSchemaVersion`을 함께 올리면, 이미 근거 조회 응답에 있는 이 값으로 구분할 수 있다 |

B나 C를 고르면 마지막 방법이 필요하다. **version을 올리지 않고 Compute만 바꾸면 두 정의가 섞이고, 응답만 보고는 가릴 수 없다.**

### 같은 파일을 다시 처리할 때의 충돌

snapshot ID는 파일 ID와 행 번호로만 만들어진다. 같은 파일을 새 정의로 다시 처리하면 ID는 같고 내용이 다른 행이 나오고, 발행은 `RESULT_ITEM_CONFLICT`로 거절된다.

이 충돌은 **정의를 바꾸지 않아도 생긴다**. 비교가 행의 JSON 전체를 보는데 그 안에 처리 시각인 `capturedAt`이 있다. 정본의 key는 `evidenceSchemaVersion`까지 포함하지만
[table의 기본 key](https://github.com/refinvest-dev/core-api/blob/843e4784d57fa2e957211789f2182560bb0b752f/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql#L72-L84)는 Book과 snapshot ID다. code를 읽어 확인했고 실행하지는 않았다.
Go에는 아직 재처리가 없어 지금 막히는 기능은 없다. 원장 재처리를 구현하기 전에 풀어야 할 문제이며 이 결정과는 별개다.

## Context에서 정할 것

| 항목 | 제안 |
|---|---|
| 정의 | 그 행이 차지하는 원본 byte를 줄바꿈까지 그대로 SHA-256한 값, 소문자 16진수 |
| 경계 | BOM은 첫 줄에만 있어 행의 hash에 들어가지 않는다. 마지막 행에 줄바꿈이 없으면 없는 대로 계산한다. 따옴표 안에 줄바꿈이 있으면 여러 줄을 한 행으로 본다 |
| 뜻 | "이 파일의 이 줄"을 확인하는 값이다. 다른 파일의 같은 거래를 찾는 데 쓰지 않는다. 그 일은 record ID가 한다 |
| 나중에 정의를 바꿀 때 | `evidenceSchemaVersion`을 함께 올린다. 이전 행은 이전 정의로 읽는다 |
| 이미 저장된 행 | 고치지 않는다 |

## 채택하면 할 일

| 저장소 | 할 일 |
|---|---|
| Context | ADR, Data Lifecycle §5.2, [Persistence](https://github.com/refinvest-dev/context/blob/68949b5b618f9c099c7c771ccca16185e26dcd7c/docs/trading-review/TRADING_REVIEW_PERSISTENCE.md)의 "canonical row hash" 두 곳. OpenAPI의 형식은 그대로이고 설명만 더한다 |
| Compute | code는 그대로. 줄바꿈·마지막 행·따옴표 안의 줄바꿈을 고정하는 test를 더한다 |
| integration | fixture 40개와 검증기를 같은 정의로 맞춘다. 연결 시험은 지금 어느 정의든 받으므로 `CSV_LINE`만 통과하게 좁힌다 |
| Go·Core·Web | 없음 |

## 함께 드러난 점

거래 행의 hash에는 UID와 거래·주문 번호의 원문이 들어가며 비밀 key를 쓰지 않는다. 세 정의가 모두 같다. 나머지 열은 같은 응답에 보이므로, 응답을 얻은 사람이 거래 번호와 주문 번호를 이미 안다면
UID를 하나씩 넣어 맞는지 확인할 수 있다. Data Lifecycle §5.1은 UID를 snapshot에 저장하지 않고 번호는 되돌릴 수 없는 별칭으로만 남기라고 한다.

응답은 owner에게만 가므로 당장 막을 일로 보지는 않는다. 다만 별칭이 지키려는 것을 이 값이 약하게 만드는지는 Context가 판단해야 한다. 줄이려면 공개 응답에서 이 값을 빼는 방법이 있고,
그것은 어느 안과도 함께 고를 수 있다.

## 확인한 방법

- 2026-12-28에 Compute `4deca52`의 parser를 저장소 밖 script로 불렀다. 셀 정의는 §5.2의 글대로 직접 만들었다. 정본에 vector가 없어 맞는지 대조할 기준은 없다.
- LF와 CRLF 파일에서 `sed -b -n '2p' trade-history.csv | sha256sum`이 첫 거래의 값과 같았다. 따옴표 안에 줄바꿈이 있으면 행과 줄이 어긋나 이 방법을 쓸 수 없다.
- 저장·충돌·쓰임은 Context `68949b5`, Go `4958dbb`, Core `843e478`, integration `0c4ff54`의 code와 SQL을 읽었다. 운영 DB는 조회하지 않아 저장된 행의 수를 모른다.
