// This file is generated from ../backend/api/openapi.yaml by scripts/generate-operations.mjs.
import type { HealthCheckData, HealthCheckResponse, LoginData, LoginResponse, RefreshSessionData, RefreshSessionResponse, LogoutData, LogoutResponse, ChangePasswordData, ChangePasswordResponse, BootstrapPlatformData, BootstrapPlatformResponse, GetMeData, GetMeResponse, GetDashboardData, GetDashboardResponse, GetMyEnrolmentsData, GetMyEnrolmentsResponse, ListTenantsData, ListTenantsResponse, ProvisionTenantData, ProvisionTenantResponse, DeleteTenantData, DeleteTenantResponse, ListUsersData, ListUsersResponse, CreateUserData, CreateUserResponse, ListRolesData, ListRolesResponse, AssignRoleData, AssignRoleResponse, RemoveRoleData, RemoveRoleResponse, ListCoursesData, ListCoursesResponse, CreateCourseData, CreateCourseResponse, GetCourseData, GetCourseResponse, GetCourseDraftData, GetCourseDraftResponse, SaveCourseDraftData, SaveCourseDraftResponse, PublishCourseData, PublishCourseResponse, EnrolInCourseData, EnrolInCourseResponse, GetEnrolmentOutlineData, GetEnrolmentOutlineResponse, GetLessonData, GetLessonResponse, CompleteLessonData, CompleteLessonResponse, ListAuditEventsData, ListAuditEventsResponse, VerifyAuditChainData, VerifyAuditChainResponse } from './types.gen'

export const operations = {
  "healthCheck": { method: "GET", path: "/healthz" },
  "login": { method: "POST", path: "/api/auth/login" },
  "refreshSession": { method: "POST", path: "/api/auth/refresh" },
  "logout": { method: "POST", path: "/api/auth/logout" },
  "changePassword": { method: "POST", path: "/api/auth/password/change" },
  "bootstrapPlatform": { method: "POST", path: "/api/platform/bootstrap" },
  "getMe": { method: "GET", path: "/api/me" },
  "getDashboard": { method: "GET", path: "/api/me/dashboard" },
  "getMyEnrolments": { method: "GET", path: "/api/me/enrolments" },
  "listTenants": { method: "GET", path: "/api/platform/tenants" },
  "provisionTenant": { method: "POST", path: "/api/platform/tenants" },
  "deleteTenant": { method: "DELETE", path: "/api/platform/tenants/{id}" },
  "listUsers": { method: "GET", path: "/api/users" },
  "createUser": { method: "POST", path: "/api/users" },
  "listRoles": { method: "GET", path: "/api/roles" },
  "assignRole": { method: "POST", path: "/api/users/{id}/roles" },
  "removeRole": { method: "DELETE", path: "/api/users/{id}/roles/{binding}" },
  "listCourses": { method: "GET", path: "/api/courses" },
  "createCourse": { method: "POST", path: "/api/courses" },
  "getCourse": { method: "GET", path: "/api/courses/{id}" },
  "getCourseDraft": { method: "GET", path: "/api/courses/{id}/draft" },
  "saveCourseDraft": { method: "PUT", path: "/api/courses/{id}/draft" },
  "publishCourse": { method: "POST", path: "/api/courses/{id}/publish" },
  "enrolInCourse": { method: "POST", path: "/api/courses/{id}/enrolments" },
  "getEnrolmentOutline": { method: "GET", path: "/api/enrolments/{id}/outline" },
  "getLesson": { method: "GET", path: "/api/enrolments/{id}/lessons/{lesson}" },
  "completeLesson": { method: "PUT", path: "/api/enrolments/{id}/lessons/{lesson}/completion" },
  "listAuditEvents": { method: "GET", path: "/api/audit/events" },
  "verifyAuditChain": { method: "GET", path: "/api/audit/verify" },
} as const

export type OperationTypes = {
  "healthCheck": { data: HealthCheckData; response: HealthCheckResponse }
  "login": { data: LoginData; response: LoginResponse }
  "refreshSession": { data: RefreshSessionData; response: RefreshSessionResponse }
  "logout": { data: LogoutData; response: LogoutResponse }
  "changePassword": { data: ChangePasswordData; response: ChangePasswordResponse }
  "bootstrapPlatform": { data: BootstrapPlatformData; response: BootstrapPlatformResponse }
  "getMe": { data: GetMeData; response: GetMeResponse }
  "getDashboard": { data: GetDashboardData; response: GetDashboardResponse }
  "getMyEnrolments": { data: GetMyEnrolmentsData; response: GetMyEnrolmentsResponse }
  "listTenants": { data: ListTenantsData; response: ListTenantsResponse }
  "provisionTenant": { data: ProvisionTenantData; response: ProvisionTenantResponse }
  "deleteTenant": { data: DeleteTenantData; response: DeleteTenantResponse }
  "listUsers": { data: ListUsersData; response: ListUsersResponse }
  "createUser": { data: CreateUserData; response: CreateUserResponse }
  "listRoles": { data: ListRolesData; response: ListRolesResponse }
  "assignRole": { data: AssignRoleData; response: AssignRoleResponse }
  "removeRole": { data: RemoveRoleData; response: RemoveRoleResponse }
  "listCourses": { data: ListCoursesData; response: ListCoursesResponse }
  "createCourse": { data: CreateCourseData; response: CreateCourseResponse }
  "getCourse": { data: GetCourseData; response: GetCourseResponse }
  "getCourseDraft": { data: GetCourseDraftData; response: GetCourseDraftResponse }
  "saveCourseDraft": { data: SaveCourseDraftData; response: SaveCourseDraftResponse }
  "publishCourse": { data: PublishCourseData; response: PublishCourseResponse }
  "enrolInCourse": { data: EnrolInCourseData; response: EnrolInCourseResponse }
  "getEnrolmentOutline": { data: GetEnrolmentOutlineData; response: GetEnrolmentOutlineResponse }
  "getLesson": { data: GetLessonData; response: GetLessonResponse }
  "completeLesson": { data: CompleteLessonData; response: CompleteLessonResponse }
  "listAuditEvents": { data: ListAuditEventsData; response: ListAuditEventsResponse }
  "verifyAuditChain": { data: VerifyAuditChainData; response: VerifyAuditChainResponse }
}
