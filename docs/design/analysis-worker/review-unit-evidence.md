# C11 결정 자료 — 거래의 근거 조회

상태: **[ADR-108](https://github.com/refinvest-dev/context/blob/6b0a1c7659a7ab0805b34089afa4467bc27e6e99/docs/TRADING_REVIEW_UNIT_EVIDENCE_POLICY.md)이 안 4를 채택했다**(2026-12-27). 정본은 그 정책이고 이 문서는 결정에 쓴 비교 자료다. Go 구현은
[검증 기록](../../../engineering/ANALYSIS_UNIT_EVIDENCE_READ_VERIFICATION.md)에 있다. 아래는 제안할 때의 내용이라 "미채택", "구현하지 않았다"는 말은 그때의 상태다.
[ADR-106](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_ANALYSIS_RESULT_READ_POLICY.md#다음-차수)이 다음 차수로 미룬 `getReviewUnitEvidence`를 다룬다.
후보는 [LP05](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_LEDGER_EVIDENCE_DRAFT.md)와
[ADR-078의 조회 초안](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/openapi/drafts/trading-review-analysis-read.yaml)이며 둘 다 채택되지 않았다.

이 조회는 "이 거래와 지표가 CSV의 어느 행에서 나왔는가"에 답한다. 거래(ReviewUnit) → 할당 → 거래 record → 원본 행 순서로 따라간다.

## 결론

**거래 하나의 근거를 Metric과 상관없이 할당 단위로 나눠 읽는다. Metric별 역할은 같은 응답에 목록으로 싣는다.** (아래의 안 4)

- 근거는 Metric에 따라 달라지지 않는다. 어느 Metric의 어느 역할로 보든 그 거래의 근거 전체를 가리킨다. 그래서 요청에 `metricId`를 받을 이유가 없다.
- 할당 100개를 담은 page가 약 241 KB다. 중계 한도 2 MiB의 8분의 1이다.
- 필요한 값은 모두 저장돼 있다. Compute의 계산과 결과 형식은 바꾸지 않아도 된다.

지금 공개 OpenAPI에 적힌 형태(안 1)는 쓸 수 없다. 크기 때문이 아니라 **담지 못하는 근거가 있어서**다.

**함께 정해야 할 것:** 가려진 거래 번호의 형식이 계약과 실제 값에서 다르다. 어느 안을 고르든 이대로 열면 응답이 공개 schema를 어긴다.
[아래](#계약과-실제-값이-다른-곳)에 따로 적었다.

## 저장된 근거의 모양

| 사실 | 근거 |
|---|---|
| 할당 하나의 record는 정확히 3개다: 체결, 수수료, 거래소 보고 손익 | [결과 무결성 문서의 V2 절](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_NORMALIZATION_RESULT_INTEGRITY.md#v2-analytics-입력-보충-section-adr-070)이 정한다 |
| 그 셋은 같은 CSV 행에서 나온다 | Compute 구현. 계약이 정한 것은 아니다 |
| 할당에 속하지 않는 근거는 거래마다 0개 또는 1개이고, 언제나 거래소의 Position 요약 record다 | Compute 구현. 계약은 "포함될 수 있다"고만 한다 |
| 한 거래의 모든 membership은 할당·record·원본 행 목록이 똑같다 | Compute 구현. 계약은 목록이 있다는 것만 정한다 |
| 한 거래가 여러 membership을 가질 수 있다 | 아래 표본에서 최대 8개 |

Compute 구현이라고 적은 세 줄은 무작위 합성 분석 25개에서 확인했다. membership 3,483개, 거래 773건이고 예외가 없었다. Go의 결과 검증은 참조가
존재하는지만 보고, 목록이 그 거래의 근거 전체와 같은지는 보지 않는다.

LP05는 할당 하나에 근거가 얼마나 달릴지 몰라 크기를 걱정했다. 정규화 결과 V2가 3개로 정했으므로 그 걱정은 풀렸다. 분석은 V2 Revision만 받는다.
남는 것은 **할당의 수**다. 거래 하나가 여러 번에 나눠 체결되면 할당이 그만큼 생기고 상한이 없다.

## 선택지

| 안 | 요청 | item 하나 | 공개 계약의 변화 |
|---|---|---|---|
| 1. 지금 schema 그대로 | `page`, `size` | record 하나 | 없음 |
| 2. 지금 schema에서 할당을 쪼개지 않음 | `page`, `size` | record 하나. page에는 할당 단위로 담음 | `size`·`total`의 뜻이 바뀜 |
| 3. ADR-078 초안 | `metricId` 필수 | 할당 하나. 할당 밖 근거는 다른 경로 | 조회 2개, scope 2개, 새 schema |
| **4. Metric과 무관한 할당 묶음** | `page`, `size` | 할당 하나. 할당 밖 근거와 역할은 응답 상단 | 조회 1개, scope 1개, 응답 schema 교체 |
| 5. 거래 전체를 한 번에 | 없음 | 나누지 않음 | 조회 1개, scope 1개, 응답 schema 교체 |

### 응답 크기

실제 Compute code로 만든 정규화 결과를 각 안의 모양으로 바꿔 잰 JSON의 크기다.

| 거래의 모양 | 안 1 | 안 2 | 안 3 | 안 4 | 안 5 |
|---|---:|---:|---:|---:|---:|
| 체결 2번으로 끝난 거래 | 10.6 KB | 10.6 KB | 9.5 KB | 7.6 KB | 7.6 KB |
| 할당 100개, `size=20` | 35 KB | 104 KB | 92 KB | 49 KB | 241 KB |
| 할당 100개, `size=100` | 174 KB | 521 KB | 461 KB | 241 KB | 241 KB |
| 할당 1,000개, `size=100` | 174 KB | 521 KB | 462 KB | 241 KB | **2.4 MB** |
| 할당 10,000개, `size=100` | 174 KB | 522 KB | 462 KB | 242 KB | **24.0 MB** |

- 안 1~4는 모두 2 MiB 안이다. **크기는 안 1~4를 가르는 기준이 아니다.** 안 5만 할당 약 870개에서 한도를 넘는다.
- 안 1의 `size`는 record 수라서 100개가 할당 33개와 record 하나다. 할당이 page 경계에서 쪼개진다.
- 첫 행의 안 1~3에는 Position 요약 근거가 빠져 있다. 안 1·2는 담을 수 없고, 안 3은 다른 조회로 읽는다(약 1.4 KB).
- 안 2·3이 안 4보다 약 두 배 큰 것은 record 셋이 같은 원본 행을 세 번 싣기 때문이다.
- 안 4의 값에는 역할 목록 14개(약 1.4 KB)를 넣었다.

### 고르지 않은 이유

- **안 1·2는 근거를 다 담지 못한다.** item마다 `allocation`이 필수라 Position 요약처럼 할당이 없는 근거를 넣을 자리가 없다. 표본에서 분석
  결과에 든 거래의 81%(750건 중 605건)가 그런 근거를 가졌다. `membershipRole`도 하나만 넣을 수 있는데 한 거래의 역할은 여럿이다. `allocationId`가 없어 어느 record끼리 한
  할당인지 알 수 없고, 안 1은 [API §7](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_REVIEW_API.md#7-evidence-query)의 "할당을 page 경계에서 나누지 않는다"도 어긴다.
- **안 3은 같은 내용을 Metric마다 다시 읽게 한다.** `metricId`를 바꿔도 할당과 원본 행은 그대로이고 `membershipIds`만 달라진다. Position 요약 한 건을 위해 조회와
  scope를 하나 더 두는 부담도 있다.
- **안 5**는 가장 단순하지만 잘게 체결된 거래에서 실패한다. 자르는 것은 금지돼 있어 나눠 읽을 방법이 필요하다.
- **서버가 발급하는 참조값으로 문맥을 고르는 방법**(LP05의 대안)은 ADR-106이 결과 사슬에 그런 참조를 쓰지 않기로 해 뺐다.

안 4는 LP05의 우선안에서 문맥 선택을 뺀 것이고, LP05가 적은 "Metric과 무관한 근거만 반환하는 대안"에 가깝다. LP05가 문맥을 요구한 까닭은 역할을 추정해 채우는
일을 막기 위해서였다. 안 4는 추정하지 않고 저장된 역할을 모두 보여 준다.

## 안 4의 응답

필드 이름은 후보다.

| 위치 | 내용 |
|---|---|
| 상단 | `analysisRunId`, `reviewUnitId`, `ledgerRevisionId`, `evidenceSchemaVersion`, `page`, `size`, `total`(할당 수) |
| `memberships[]` | 이 거래의 `metricId`, `role`, `exclusionReason` 전부. 모든 page에서 같다 |
| `directEvidence[]` | 할당에 속하지 않는 record와 그 원본 행. 모든 page에서 같다. 없으면 빈 배열 |
| `items[]` | `allocationId`, `allocation`(지금 schema), `records[]` 3개, `sourceEvidence[]`(중복 없이) |

`TradingRecordEvidence`와 `SourceEvidenceSnapshot` schema는 그대로 쓴다. record는 `sourceEvidenceSnapshotId`로 원본 행을 가리킨다.

이 응답은 ADR-106이 함께 미룬 "첫 20개 뒤의 membership을 읽는 방법"도 대신한다. 어떤 역할의 거래가 무엇인지는 `listReviewUnits`의 filter로 이미 읽을 수 있고,
빠져 있던 `exclusionReason`은 거래를 열면 보인다. membership 목록 조회를 따로 만들지 않아도 된다. 전체 사유를 한 번에 받는 화면이 생기면 그때 다시 정한다.

`scalarInputs`·`observations`·`relations`의 공개는 이 조회에 필요하지 않다. 계속 미뤄 둘 것을 제안한다.

## Context에서 정할 것

| 항목 | 제안 |
|---|---|
| 공개 operation | `getReviewUnitEvidence`, 지금 경로 그대로 |
| 내부 operation | `getOwnerReviewUnitEvidence`, `GET /internal/trading-review/v1/analysis-runs/{analysisRunId}/review-units/{reviewUnitId}/evidence` |
| 위임 scope | `trading-review:analysis:review-unit-evidence:read` |
| 판정·오류·삭제 | ADR-106의 단건 ReviewUnit 조회와 같다. 결과가 가리키지 않는 거래는 `404` |
| `page`·`size`·`total` | 할당 수 기준. 기본 0·20, 최대 100. 할당이 없는 거래는 `total` 0, 빈 `items` |
| item의 순서 | `allocationId` 순서. [이유](#순서) |
| `membershipRole`·`exclusionReason` | item에서 빼고 `memberships`로 옮긴다 |
| `evidenceHash` | 뺀다. 결과 전체의 membership 목록을 요약한 hash라 이 응답을 검증하는 데 쓸 수 없고, Review 응답에 이미 있다 |
| `evidenceSchemaVersion` | 유지한다. Revision에 고정된 원본 행 snapshot의 schema version이다 |
| `rawAvailability` | 원본 파일의 삭제가 끝난 뒤에만 `DELETED` |
| `rawReparseAvailable` | ImportSession 조회와 같은 규칙(보관 중이고 기한 전). 삭제가 진행 중이면 `AVAILABLE`이면서 `false`일 수 있다 |
| 근거가 어긋날 때 | record나 원본 행이 저장에 없으면 건너뛰지 않고 `500` |
| 중계 한도 | 2 MiB. 넘으면 자르지 않고 실패한다 |
| 결과 무결성 규칙 | "membership의 세 목록은 그 거래의 근거 전체와 같다"를 계약에 넣고 Go가 발행 전에 검사한다 |
| 할당 밖 근거 | Position 요약 최대 1개임을 계약에 넣는다. 넣지 않으면 `directEvidence`에 상한이 없다 |

마지막 두 줄이 안 4의 전제다. 지금의 Compute는 이미 그렇게 만들므로 결과의 형식과 hash는 바뀌지 않는다. 앞으로 Metric마다 다른 근거를 가리키게 된다면 안 3의 문맥
선택이 다시 필요하다.

### 순서

`allocationId`는 hash라서 그 순서는 체결 순서가 아니다. 사용자는 시간순을 기대하겠지만 정확히 만들 수 없다.

- Compute는 같은 초의 체결을 거래소의 거래 번호로 정렬한다. 거래 번호의 원문은 발행된 결과에 없다. CSV의 시각은 초 단위라 같은 초의 체결이 흔할 수 있다.
- 시각과 행 번호로 정렬하면 보기에는 낫지만 같은 초 안에서는 계산에 쓴 순서와 다를 수 있다. 계산 순서처럼 읽히면 안 된다.

`allocationId` 순서로 두고 각 item의 `occurredAt`과 `action`을 보이는 쪽을 제안한다. 화면이 시간순 page를 꼭 요구하면
`occurredAt` → `sourceRowNumber` → `allocationId`가 차선이며, 표시용 순서임을 계약에 적어야 한다.

## 계약과 실제 값이 다른 곳

원본 행의 거래 번호와 주문 번호는 원문 대신 별칭으로 저장한다. 별칭의 앞부분이 서로 다르다.

| 값 | 공개 OpenAPI와 [Data Lifecycle §5.1](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/TRADING_DATA_LIFECYCLE.md#51-allowlist와-masking) | [Compute가 만드는 값](https://github.com/refinvest-dev/compute-api/blob/eb3410050ceb5143e9812a25bb185440f2d2bd37/src/refinvest/application/normalization_payload.py) |
|---|---|---|
| `maskedTradeId` | `tid_…` | `tra_…` |
| `maskedOrderId` | `oid_…` | `ord_…` |

내부 Compute OpenAPI에는 형식이 없고 Go의 수신 검증도 형식을 보지 않아 지금까지 드러나지 않았다. 이 값을 공개하는 조회가 아직 없기 때문이다. 고칠 방법은 둘이다.

- **계약을 실제 값에 맞춘다(제안).** 문서와 OpenAPI의 pattern만 바뀐다. 이미 발행된 snapshot도 그대로 읽힌다.
- Compute를 계약에 맞춘다. 정규화 결과의 hash와 구현 digest가 바뀌고, 이미 발행된 snapshot은 여전히 계약을 어긴다.

Go가 응답에서 앞부분만 바꿔 보내는 방법은 제안하지 않는다. 저장된 근거와 보여 준 근거가 달라진다.

## 계약 영향

| 저장소 | 할 일 |
|---|---|
| Context | 정책 문서와 ADR, 공개·내부 OpenAPI, Member Authority의 scope, API §7, 결과 무결성 문서 두 줄, 별칭 pattern. LP05와 ADR-078 초안의 상태 표시 |
| Compute | 없음(별칭을 계약 쪽으로 맞출 때만 있음) |
| Go | Record의 `analysisreview` 공개 contract에 근거 읽기, Analysis의 조회·HTTP·scope, 발행 전 membership 검사, 선택 설정의 caller 권한 하나 |
| Core | 중계 하나와 설정 하나, scope 등록 |
| integration | [분석 서비스 검증](https://github.com/refinvest-dev/integration/blob/cc995ce4514d4057724a9f87f357d707eca8312a/docs/analysis-main-e2e.md)에 원본 행까지 따라가는 시나리오. 기대값은 CSV 행에서 손으로 정할 수 있다 |
| Web | 아직 거래 화면이 없어 고칠 소비자가 없다 |

기존 계산 결과, `resultHash`, 이미 구현한 여덟 operation의 응답은 바뀌지 않는다. 같은 경로의 응답 schema를 바꾸지만 구현도 소비자도 없으므로 ADR-106처럼 새 version을
만들지 않아도 된다고 본다.

분석 접수를 여는 조건에 이 조회를 넣을 필요는 없다. 다만 [ROADMAP](https://github.com/refinvest-dev/context/blob/1a61f8d6983b967ccbf98adce839f7e6af9c42e2/docs/ROADMAP.md)의 TR-1 종료 조건인 "source row까지 drill-down"에는 필요하다.

### Go에서 읽는 방법

새 table이 필요하지 않다. 거래의 할당은 `trading_ledger_review_units`, 할당별 record 목록은 `trading_ledger_analytics_supplement`에서 거래의 key로 읽고, page에 든
record와 원본 행만 key로 찾는다. 역할은 분석 결과의 membership table에 있다.

- 두 JSON은 거래 전체를 담는다. 할당 10,000개면 5.0 MB와 7.1 MB이고 page마다 다시 읽는다. **DB에서 걸리는 시간은 재지 않았다.** 느리면 할당 table에 거래별 색인을 더하는
  migration을 검토한다.
- 거래 하나의 membership을 찾는 색인은 없다. 구현할 때 실행 계획을 보고 더할지 정한다.

## 알려 둘 한계

- 같은 CSV 안에 똑같은 체결 행이 두 번 있으면 Compute는 하나로 합치고 앞선 행 하나만 근거로 남긴다. 다른 행의 snapshot은 저장돼 있지만 이 조회에는 나오지 않는다.
- 응답은 owner에게 허용된 열만 담는다. 원본 행 전체, 파일 이름, 다운로드 주소는 담지 않는다.

## 측정 방법

- 2026-12-27, Windows 11에서 Compute `eb34100`의 정규화와 결과 조립 code를 저장소 밖 script로 불렀다. DB·HTTP·Worker는 거치지 않았고, 각 안의 응답은 그 결과를 모양만 바꿔
  만든 것이다. Go와 Core에 구현하지 않아 시간과 메모리는 재지 않았다.
- 크기 측정의 입력은 한 종목을 여러 번 나눠 사고판 거래이고, 가격·수량·수수료를 긴 자릿수로 넣었다. 자릿수나 종목 이름이 더 길면 조금 더 커진다.
- 역할과 할당 밖 근거의 확인은 거래 30건씩의 무작위 합성 입력 25개다. 모든 경우의 증명이 아니다. 여러 종목과 반전 거래는 넣지 않았다.
- 실제 사용자의 거래 하나가 몇 번에 나뉘어 체결되는지는 모른다.

대조한 source는 Go `6884e24`, Context `1a61f8d`, Compute `eb34100`, Core `c6c12f0`이다.
