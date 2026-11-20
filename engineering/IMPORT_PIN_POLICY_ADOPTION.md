# Import pin hash·terms·원 승인 출처 정책 확정

검토일: 2026-11-20. Context 검토 전 `ff7d0695c737c005d2f605699105bbbc8501273b`·확정 source `920967c2184405d25002a1c8e74c125b5b41d636`,
Go `a19fd24cca10733cbd85b67cef18f76b0fb9ec95`, Core `a25422c12a781d854713defc2f9cf4169aed70e2`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`를 기준으로 한다.
Go #97의 병합을 API로 확인했다. 사용자의 규칙 확정 요청으로 [Context ADR-085](https://github.com/refinvest-dev/context/blob/920967c2184405d25002a1c8e74c125b5b41d636/docs/DECISIONS.md#adr-085--import-pin-hash-terms-snapshot-and-approval-provenance)를 채택했다.
문서 merge/CI를 실제 업무/운영 수용이나 사용자 정책 채택 근거로 삼지 않는다.

## 확정한 내용

신규 적용 규칙 TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1의 정확 component/composite projection·JCS/SHA-256,
초기 Normalizer/Reconstruction·Analytics 생략, 지원 catalog/실제 terms snapshot 사전 고정과 원 승인 출처/실패 처리를 정본에 고정했다.
원 Session/mapping과 같은 Tx에 출처 연결이 필요함을 확인했다. 현재 Selection/ImportPinProfile·Insert/receipt에는 해당 최소 정보가 없어 상세 저장 설계가 필요하다.
출처 metadata는 공급 envelope나 공개 hash payload에 섞지 않는다. 현재 Port/DTO·SQL·실제 target/migration을 이 작업에서 변경하지 않았다.

## 검토한 충돌과 경계

- 신규 profile의 JCS 정렬/bytes는 scoped 규칙이다. 기존 result codec의 code point 정렬·input identity/flat registry hash·vector는 유지한다.
- component 자기 hash 하나만 제외하고 composite는 child hash를 포함한다. 재귀 삭제·선언 hash 자동 교체로 불일치를 숨기지 않는다.
- nonempty catalog가 새 승인의 조건인 것과 기존 Domain empty map·optional Analytics 구조 허용을 구분했다.
- 원 snapshot 부재/지원 종료는 실행 불가일 수 있지만 정상 receipt 복구는 오늘 provider/과거 binary 재승인을 요구하지 않는다.
- 신규 명시 출처와 입증된 legacy 읽기를 구분한다. 기존 행의 자동 새 규칙 부여/backfill·hash/JSON/ID/mapping 수정은 없다.
- 원격/동적 registry table 금지와 신규 출처 carrier 설계를 구분했다. 새로운 Aggregate/워크플로 엔진/공개 오류를 도입하지 않는다.

## 실제 검사

Context 변경 문서 링크/anchor·고정 source/공백/범위 검사와 기존 Markdown 회귀 3개·Analytics/Import/Normalization identity 정적 검사가 통과했다.
JCS 규칙은 [RFC 8785 §3.2](https://www.rfc-editor.org/rfc/rfc8785.html#section-3.2)의 원문을 확인했다.
Context 변경 Markdown 6개의 상대 링크 137개·anchor 10개·고정 source 3개 검사가 통과했다.
Go 변경 문서 링크/anchor·고정 source/공백/범위·환경/사용자 파일 20개 hash를 검사했다.
확정 Context commit의 read-only plan은 Core 문서 5개 update를 제시했다. 3개는 새로 차이가 생긴 경로이며 2개는 baseline부터 차이가 있던 경로에 이번 보완도 포함된다.
Web OpenAPI snapshot 차이 1개는 baseline plan과 동일하다. 기존 차이를 이번 변경의 sync 성공으로 보고하지 않으며 snapshot apply/E2E를 수행하지 않는다.
기존 RefResolver deprecation warning과 실제 실패를 구분한다. 새 hash/vector·provider/출처 SQL·DB/HTTP/Compute/운영 검증은 실행하지 않았다.

## 남은 산출물

정확한 신규 fixed vector·독립 검증, 원 출처/terms의 구체 carrier/공급 계약·내부 값/Port·SQL/FK/rollback/UNKNOWN·legacy inventory,
실제 승인 artifact/배포 digest·Compute 수용·authority/HTTP/운영 gate가 남아 있다. 이들은 확정 정책의 상세/증거이며 같은 다섯 정책을 반복 재승인할 이유가 아니다.
기존 manifest 합성 예시와 선행 bridge probe는 새 규칙의 고정 vector/지원 승인이 아니다. 정책 확정과 실제 구현을 지도/현황에 구분했다.
