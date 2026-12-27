package observations

import (
	"net"
	"strconv"
	"strings"
	"time"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const addressPreviewCount = 2

func mountCells(filesystem *v1.Filesystem, cells []string) {
	cells[0], cells[1] = known(filesystem.GetMount()), known(filesystem.GetType())
	cells[2], cells[3] = reportedBytes(filesystem.GetTotalBytes()), reportedBytes(filesystem.GetAvailableBytes())
	cells[4] = "rw"
	if filesystem.GetReadOnly() {
		cells[4] = "ro"
	}
}

func diskCells(disk *v1.Disk, cells []string) {
	cells[0] = known(disk.GetName())
	cells[1], cells[2] = reportedBytes(disk.GetReadBytes()), reportedBytes(disk.GetWriteBytes())
	cells[3], cells[4] = reportedNumber(disk.GetReads()), reportedNumber(disk.GetWrites())
}

func interfaceCells(network *v1.Interface, cells []string) {
	cells[0], cells[1] = known(network.GetName()), "down"
	if network.GetUp() {
		cells[1] = "up"
	}
	cells[2] = listPreview(network.GetAddresses(), addressPreviewCount)
	cells[3] = interfaceCounter(network, network.GetRxBytes())
	cells[4] = interfaceCounter(network, network.GetTxBytes())
}

// interfaceCounter keeps an explicitly unavailable counter distinct from a zero.
func interfaceCounter(network *v1.Interface, value uint64) string {
	if network.CountersAvailable != nil && !network.GetCountersAvailable() {
		return "unavailable"
	}
	return reportedBytes(value)
}

func routeCells(route *v1.Route, cells []string) {
	cells[0], cells[1] = known(route.GetDestination()), known(route.GetGateway())
	cells[2] = reportedNumber(uint64(route.GetInterfaceIndex()))
	cells[3], cells[4] = reportedNumber(uint64(route.GetTable())), reportedNumber(uint64(route.GetPriority()))
}

func neighborCells(neighbor *v1.Neighbor, cells []string) {
	cells[0], cells[1] = known(neighbor.GetAddress()), known(neighbor.GetHardwareAddress())
	cells[2], cells[3] = reportedNumber(uint64(neighbor.GetInterfaceIndex())), known(neighbor.GetState())
}

func socketCells(socket *v1.Socket, cells []string) {
	cells[0] = known(socket.GetProtocol())
	cells[1] = endpoint(socket.GetLocalAddress(), socket.GetLocalPort())
	cells[2] = endpoint(socket.GetRemoteAddress(), socket.GetRemotePort())
	cells[3], cells[4] = known(socket.GetState()), ownership(socket)
}

func ownership(socket *v1.Socket) string {
	count := len(socket.GetOwners())
	if !socket.GetOwnershipComplete() {
		if count == 0 {
			return "unknown (partial)"
		}
		return strconv.Itoa(count) + " known; partial"
	}
	if count == 0 {
		return "none in visible scan"
	}
	return strconv.Itoa(count) + "; visible scan"
}

func endpoint(address string, port uint32) string {
	if address == "" {
		return unreportedText
	}
	if port == 0 {
		return known(address) + ":0 / unknown"
	}
	return net.JoinHostPort(address, strconv.FormatUint(uint64(port), 10))
}

func identityCells(row *observationRow, cells []string) {
	identity := row.record.GetIdentity()
	cells[0] = known(identity.GetName())
	cells[1], cells[2] = known(identity.GetUserId()), known(identity.GetGroupId())
	cells[3] = "user"
	if identity.GetGroup() {
		cells[3] = "group"
	}
	if identity.GetCurrent() {
		cells[3] = "credentials"
		cells[0] = row.key.resource + " · " + known(identity.GetName())
	}
	cells[4] = strconv.Itoa(len(identity.GetMemberIds())) + " seen"
}

func capabilityCells(capability *v1.Capability, cells []string) {
	cells[0] = known(capability.GetDescriptor_().GetId())
	cells[1] = capability.GetStatus().String()
	cells[2] = capability.GetReason()
	if cells[2] == "" {
		cells[2] = known(capability.GetSource())
	}
}

func schemaCells(row *observationRow, cells []string) {
	field := row.field
	cells[0] = row.path
	cells[1] = field.Kind().String()
	if field.IsList() {
		cells[1] = "repeated " + cells[1]
	}
	if field.IsMap() {
		cells[1] = "map"
	}
	switch {
	case field.IsList(), field.IsMap():
		cells[2] = "collection"
	case field.HasPresence():
		cells[2] = "explicit"
	default:
		cells[2] = "scalar"
	}
}

func historyCells(batch *v1.Batch, cells []string) {
	cells[0], cells[1] = number(batch.GetSequence()), batch.GetKind().String()
	cells[2], cells[3] = strconv.Itoa(len(batch.GetRecords())), number(batch.GetLost())
	cells[4] = observedAge(batch.GetMetadata().GetObservedUnixNano(), time.Now())
}

func listPreview(values []string, count int) string {
	if len(values) == 0 {
		return unreportedText
	}
	preview := strings.Join(values[:min(count, len(values))], ", ")
	if len(values) > count {
		preview += " (+" + strconv.Itoa(len(values)-count) + ")"
	}
	return preview
}

func fieldType(field protoreflect.FieldDescriptor) string {
	if field.Message() != nil {
		return string(field.Message().FullName())
	}
	if field.Enum() != nil {
		return string(field.Enum().FullName())
	}
	return field.Kind().String()
}
