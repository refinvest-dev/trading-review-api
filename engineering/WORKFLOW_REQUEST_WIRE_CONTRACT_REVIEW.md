# 재처리 wire·오류·consumer 계약 연결 검토

기준일:2026-11-16. Context `ab25bb42d51218c43787d53cfd96a7e28d19a520`의 [정본](https://github.com/refinvest-dev/context/blob/ab25bb42d51218c43787d53cfd96a7e28d19a520/docs/TRADING_REVIEW_REPROCESSING_WIRE_CONTRACT.md)·[consumer 수용 계획](https://github.com/refinvest-dev/context/blob/ab25bb42d51218c43787d53cfd96a7e28d19a520/docs/TRADING_REVIEW_REPROCESSING_CONSUMER_ACCEPTANCE.md)·[public YAML](https://github.com/refinvest-dev/context/blob/ab25bb42d51218c43787d53cfd96a7e28d19a520/openapi/drafts/trading-review-reprocessing-public.yaml)·[internal YAML](https://github.com/refinvest-dev/context/blob/ab25bb42d51218c43787d53cfd96a7e28d19a520/openapi/drafts/trading-review-reprocessing.yaml)·[정적 checker](https://github.com/refinvest-dev/context/blob/ab25bb42d51218c43787d53cfd96a7e28d19a520/scripts/verify-trading-review-reprocessing-draft.py)를 고정한다.
관련 선행 ADR-082 채택 Context#79/Go#77의 병합을 확인한 뒤 최신 main에서 분리한 작업이다. 현재 정책/수치의 재승인을 요구하지 않는다.

## 확정·변경 범위

method+route→trading-reprocessing-admission-v1·기존 namespace, 접수 Request*와 과거 View 분리, 오류/동일 요청 재시도·Core bounded 원문 중계·consumer 수용 계획을 연결했다.
Root/부분 oneOf 제약의 추가 필드 처리를 구분하고 신규 정수 token 검증도 Request*에만 한정했다. 기존 shared schema/active API·hash/vector/legacy·원 receipt를 보존했다.
public relay502/504를 internal Go 응답으로 확대하지 않으며413/415는 접수 전용이다. 같은 key의 다른 profile을 새 namespace로 취급하지 않는다.

## 실행한 검사

Context 정적 검사:8operations·168schema examples·275schema cases·68request-profile boundaries·38rejected mutations. 선택 date-time format extras 없이 신규 calendar 검증을 수행하는 회귀와 최소 CI 환경 모사도 통과했다. 기존 Markdown 회귀3개·impact 회귀2개·Analytics 정적 검사 통과.
Context 변경15파일(12Markdown)의 링크/anchor/고정 source·허용 범위·AST/fence/공백·사용자/환경20파일 보존을 검사했다.
Go 변경13문서의 상대 링크273개·anchor1개·고정 source53개, 전체234문서의 상대 링크1477개 검사가 통과했다.
공백/허용 범위·사용자/환경20파일 hash 보존과 고정 Context commit의 read-only snapshot 영향 계획도 통과했다. consumer snapshot은 직접 적용하지 않았다.

## 미실행·후속 범위

새 Core/Go/Web 업무 코드·DTO/handler/relay/decoder·Store/SQL/DDL/migration·Worker를 구현하지 않았다.
실제 HTTP/인증/CSRF/위임·Core 두 hop bytes·memory/load·same-key/UNKNOWN/삭제·producer/DTO/hash/Compute 전체 왕복·E2E는 미실행이다.
synthetic JSON byte/depth/Unicode/정수 probe는 운영 ingress 구현/heap 증거가 아니다. 기존 View permissiveness 사례도 legacy 업무 의미 수용을 입증하지 않는다.
legacy/배포 consumer inventory·원 profile 지원·Member/commit 선형화·child/private/삭제/actual absence·DB/단일 writer/키/복구 조건은 관련 gate로 별도 남는다.
현재 범위와 다음 명시 구현/기술 검증은 [준비도](DESIGN_READINESS.md)·[구현 현황](IMPLEMENTATION_STATUS.md)에서 구분한다.
