# CreateImportSession 채택 정책 연결·재검토

검토일: 2026-11-17. Go `a50a0e514d4260d787911fd6203a95e7ef5f4bec`, Context 검토 전 `05113497520c9425d9ec9f130d5902797adefac1`, 채택 정책 source `45473fb6f180cb2374e4b60ff1b2f9734edf8fab`, Core `f7fe434a8d65d0d826d9750da0272cb04f8189a5`.
[ADR-084 정본](https://github.com/refinvest-dev/context/blob/45473fb6f180cb2374e4b60ff1b2f9734edf8fab/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)에
사용자의 재검토 후 반영 요청을 근거로 Create 한정 정책을 확정했다. [착수 범위](../docs/design/import-create-implementation.md)와 함께 읽는다.

## 재검토 결과와 보완

원 pin/replay·legacy A·scalar 100·ACTIVE parent·작은 provider/동일 Tx 방향은 유지했다.
다만 다음 모호성을 제거했다.

- known key는 원 mapping/pin으로 비교한다. retired policy의 신규 지원 여부·신규 provider 장애를 known replay의 새 접수 근거로 삼지 않는다.
- 현재 권위/Guard 뒤 다른 policy/Book payload는 conflict이며 원 resource/pin 손상은 안전한 저장/의존성 오류다. NULL→0·legacy default 복구 없음.
- Unicode 검사는 raw UTF-8뿐 아니라 단독 surrogate escape도 거절해야 한다. decoder가 대체한 뒤 RuneCount만 확인해서는 부족하다.
  정상 U+FFFD와 escape 표기만 다른 동일 문자열은 별도 identity로 만들지 않는다.
- current는 신규 선택 snapshot의 label이다. commit 순간 최신 보장과 실행 지원/차단 gate는 구분하며 준비한 pin을 중간 current로 덮어쓰지 않는다.
- archive의 기존 Create 거절/오류 호환을 유지하되 Tombstone/삭제 부작용을 만들지 않는다. terminal/raw-only replay는 원 SessionID 복구이고 신규 실행/권한이 아니다.
- 후속 Validate target 기본값/current equality와 provider 실행 지원 차이는 남긴다. Create 결정을 Validate/Retry 전체 채택으로 확대하지 않는다.

## CIS-G와 실제 상태

| 범위 | 현재 결정 | 남은 구현/검증 |
|---|---|---|
| G01/02 | Create 생성 pin·원 policy replay·namespace/A/입력 동등성 채택 | 실제 provider/profile·legacy oracle/원 binding 복구·동시 접수 |
| G03 | 유효 scalar 100·strict encoding·원문 보존 채택 | 실제 Go decoder·Core relay/Web·경계/escape/invalid 입력 수용 |
| G04 | ACTIVE parent 유지·진전 상태/raw-only replay와 full 삭제 구분 채택 | 현재 authority/Guard·tombstone/owner·실제 조회/동시성 |
| G05/06 | 작은 승인 provider와 Tx/순서/UNKNOWN 보장 채택 | 정확 manifest/typed capability·carrier/SQL/FK/unique graph·전체 writer·실제 DB/운영 |

Context 현재 OpenAPI는 설명만 보완한다. Go C/Q/Result·Domain/Application/Store·HTTP/Worker·migration은 추가하지 않았다.
원 [CIS-A01~12](../docs/design/import-create-implementation.md#수용-계획과-현재-증거)는 이번 정책의 후속 수용 계획이며 아직 미실행이다.
과거 [착수 조사](IMPORT_CREATION_SCOPE_REVIEW.md)의 당시 미채택 문구/source는 역사 기록으로 유지한다.

## 검증과 미실행

검사는 변경 Markdown 링크/anchor·fence/공백·고정 source SHA/path·허용 diff·기존 Go 129개/비대상 파일·사용자 환경 보존,
Context의 기존 Markdown 회귀/정적 계약 checker, YAML의 설명 외 구조/필수/enum/hash 관련 값 보존과 read-only 전파 계획이다.
Context Markdown 회귀 3개와 기존 정적 계약 검사 총 8개 명령이 통과했다. 변경 문서 상대 링크/anchor·고정 source는 Context 214/5/21, Go 230/7/26이며 Go 코드 129개와 사용자/환경 파일 20개를 보존했다. YAML은 description을 제외한 구조/값이 기준 commit과 일치한다.
Context 고정 commit의 read-only 전파 계획은 Core 25개·Web 1개 add/update를 제시했다. 이는 해당 revision과 소비자 snapshot 전체 차이이며 이번 PR만의 변경 수가 아니다. 직접 snapshot apply는 하지 않았다. PR head CI는 별도로 확인하며 로컬 기록은 integration ignored `.integration-data/`에 둔다.

미실행: CIS-A01~12·새 Import 업무/SQL/경합·실제 provider/strict decoder·Core JVM/consumer/HTTP·UNKNOWN/부하/E2E·DB history/ID/backup/단일 writer 인계.
기존 CI·정적 checker 성공을 새 정책의 실제 업무 수용으로 해석하지 않는다. Context 선행 PR → Go 연결 PR 순서이며 자동 merge·snapshot apply는 수행하지 않는다.
